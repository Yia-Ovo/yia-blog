package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

const (
	defaultGitTimeout = 3 * time.Second
	maxGitOutputBytes = 64 << 10
	maxHistoryEntries = 16
	truncationSuffix  = "\n...[truncated]"
)

// DecisionSource 标识候选决策文本的来源，严格防工具输出或模型普通回复被升格为用户授权。
type DecisionSource string

const (
	DecisionSourceUserLiteral DecisionSource = "user_literal"
	DecisionSourceToolOutput  DecisionSource = "tool_output"
	DecisionSourceModelReply  DecisionSource = "model_reply"
)

// ErrUntrustedDecisionSource 表示试图将非用户原话来源写入 UserDecisions。
var ErrUntrustedDecisionSource = errors.New("only user_literal decisions may be recorded into user_decisions")

// ErrInvalidAnchor 表示 TranscriptAnchor 包含非法本机路径或 .jsonl 文件名。
var ErrInvalidAnchor = errors.New("transcript_anchor must be a logical position without local path or .jsonl suffix")

var (
	reBearerToken  = regexp.MustCompile(`(?i)\b(Bearer)\s+[A-Za-z0-9._~+/=-]{6,}`)
	reKnownPrefix  = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{12,}|gho_[A-Za-z0-9]{12,}|AIza[0-9A-Za-z_-]{16,}|AKIA[0-9A-Z]{16})\b`)
	reKeyValuePair = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|auth[_-]?token|refresh[_-]?token|token|secret|password|passwd|authorization)\b(\s*[:=]\s*["']?)([^\s"',;}{]+)`)
)

// DecisionEntry 显式带来源标记，防止未经门禁的文本进入 UserDecisions。
type DecisionEntry struct {
	Source DecisionSource
	Text   string
}

// CaptureParams 描述一次增量 SessionLedger 快照采集的输入。
type CaptureParams struct {
	LinkID              string
	Engine              string
	NativeSessionID     string
	SwitchEpoch         uint64
	WorkspaceRoot       string
	LocalTranscriptPath string // 仅本机用于计算逻辑行号，严禁进入输出字段。
	TranscriptAnchor    string // 显式逻辑锚点（如 line:128 / turn:4），必须不含路径或 .jsonl。
	Commands            []protocol.LedgerCommandRecord
	Decisions           []DecisionEntry
	UnfinishedItems     []string
	UncertainItems      []string
	Now                 time.Time
}

type persistedLedgerFile struct {
	Version          int                            `json:"version"`
	LinkID           string                         `json:"link_id"`
	LastSeq          uint64                         `json:"last_seq"`
	VerifiedCommands []protocol.LedgerCommandRecord `json:"verified_commands"`
	UserDecisions    []string                       `json:"user_decisions"`
	UnfinishedItems  []string                       `json:"unfinished_items"`
	UncertainItems   []string                       `json:"uncertain_items"`
	Latest           *protocol.SessionLedgerView    `json:"latest,omitempty"`
	History          []protocol.SessionLedgerView   `json:"history,omitempty"`
}

// Manager 负责单调 LedgerSeq 管理、只读 Git 采集、字节预算裁剪、凭据脱敏与原子落盘。
type Manager struct {
	dir       string
	collector GitCollector
	mu        sync.Mutex
}

// NewManager 创建 SessionLedger 管理器，快照保存在 <stateDir>/ledgers/<linkID>.json。
func NewManager(stateDir string, collector GitCollector) (*Manager, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return nil, errors.New("state dir is required for ledger manager")
	}
	ledgerDir := filepath.Join(stateDir, "ledgers")
	if err := os.MkdirAll(ledgerDir, 0o700); err != nil {
		return nil, fmt.Errorf("create ledger dir: %w", err)
	}
	if collector == nil {
		collector = &ExecGitCollector{Timeout: defaultGitTimeout}
	}
	return &Manager{
		dir:       ledgerDir,
		collector: collector,
	}, nil
}

// RecordUserDecision 显式追加一条用户原话决策；若来源不是 DecisionSourceUserLiteral 则强制拒绝。
func (m *Manager) RecordUserDecision(linkID string, source DecisionSource, text string) error {
	if source != DecisionSourceUserLiteral {
		return fmt.Errorf("%w (got %q)", ErrUntrustedDecisionSource, source)
	}
	text = strings.TrimSpace(RedactSecrets(text))
	if text == "" {
		return errors.New("decision text is empty")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	pf, err := m.loadUnlocked(linkID)
	if err != nil {
		return err
	}
	pf.UserDecisions = appendLimitedStrings(pf.UserDecisions, []string{text}, protocol.LedgerMaxItems, protocol.LedgerItemMaxBytes)
	return m.saveUnlocked(linkID, pf)
}

// Latest 返回指定 linkID 最新已落盘的 SessionLedger 快照。
func (m *Manager) Latest(linkID string) (*protocol.SessionLedgerView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pf, err := m.loadUnlocked(linkID)
	if err != nil {
		return nil, err
	}
	if pf.Latest == nil {
		return nil, nil
	}
	copied := *pf.Latest
	return &copied, nil
}

// Capture 执行一次只读 Git 采集与增量合并，递增单调 LedgerSeq、裁剪预算、计算摘要并原子落盘。
func (m *Manager) Capture(ctx context.Context, params CaptureParams) (*protocol.SessionLedgerView, error) {
	if !protocol.IsValidProjectLinkID(params.LinkID) {
		return nil, fmt.Errorf("invalid link_id %q", params.LinkID)
	}
	engine, err := protocol.NormalizeEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	if !protocol.IsValidNativeSessionID(params.NativeSessionID) {
		return nil, fmt.Errorf("invalid native_session_id %q", params.NativeSessionID)
	}
	if params.SwitchEpoch == 0 {
		return nil, errors.New("switch_epoch must be >= 1")
	}

	// 严格门禁：任何非用户原话来源企图进入 UserDecisions 均报错拒绝。
	validatedDecisions := make([]string, 0, len(params.Decisions))
	for _, d := range params.Decisions {
		if d.Source != DecisionSourceUserLiteral {
			return nil, fmt.Errorf("%w (got %q)", ErrUntrustedDecisionSource, d.Source)
		}
		if cleaned := strings.TrimSpace(RedactSecrets(d.Text)); cleaned != "" {
			validatedDecisions = append(validatedDecisions, cleaned)
		}
	}

	// 严格校验逻辑锚点，严禁泄露本机路径或 .jsonl 文件名。
	anchor, err := SanitizeTranscriptAnchor(params.TranscriptAnchor)
	if err != nil {
		return nil, err
	}
	if anchor == "" && params.LocalTranscriptPath != "" {
		anchor = ComputeTranscriptAnchorFromFile(params.LocalTranscriptPath)
	}

	// 只读 Git 采集在锁外执行，避免持锁进行外部子进程 IO。
	var gitSnap GitSnapshot
	if strings.TrimSpace(params.WorkspaceRoot) != "" && m.collector != nil {
		if snap, gitErr := m.collector.Collect(ctx, params.WorkspaceRoot); gitErr == nil {
			gitSnap = snap
		}
	}

	now := params.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()

	ledgerID, err := protocol.GenerateID("ldg")
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	pf, err := m.loadUnlocked(params.LinkID)
	if err != nil {
		return nil, err
	}

	pf.VerifiedCommands = appendLimitedCommands(pf.VerifiedCommands, params.Commands, protocol.LedgerMaxCommands)
	pf.UserDecisions = appendLimitedStrings(pf.UserDecisions, validatedDecisions, protocol.LedgerMaxItems, protocol.LedgerItemMaxBytes)
	if params.UnfinishedItems != nil {
		pf.UnfinishedItems = appendLimitedStrings(nil, params.UnfinishedItems, protocol.LedgerMaxItems, protocol.LedgerItemMaxBytes)
	}
	if params.UncertainItems != nil {
		pf.UncertainItems = appendLimitedStrings(nil, params.UncertainItems, protocol.LedgerMaxItems, protocol.LedgerItemMaxBytes)
	}

	nextSeq := pf.LastSeq + 1
	view := protocol.SessionLedgerView{
		LedgerID:         ledgerID,
		LinkID:           params.LinkID,
		Engine:           engine,
		NativeSessionID:  params.NativeSessionID,
		SwitchEpoch:      params.SwitchEpoch,
		LedgerSeq:        nextSeq,
		CapturedAt:       now,
		GitHead:          truncateUTF8Bytes(strings.TrimSpace(gitSnap.Head), 64, ""),
		GitBranch:        truncateUTF8Bytes(strings.TrimSpace(gitSnap.Branch), 128, ""),
		GitStatusSummary: truncateUTF8Bytes(RedactSecrets(gitSnap.StatusSummary), protocol.LedgerGitFieldMaxBytes, truncationSuffix),
		GitDiffStat:      truncateUTF8Bytes(RedactSecrets(gitSnap.DiffStat), protocol.LedgerGitFieldMaxBytes, truncationSuffix),
		VerifiedCommands: cloneCommands(pf.VerifiedCommands),
		UserDecisions:    cloneStrings(pf.UserDecisions),
		UnfinishedItems:  cloneStrings(pf.UnfinishedItems),
		UncertainItems:   cloneStrings(pf.UncertainItems),
		TranscriptAnchor: anchor,
	}

	if err := enforceTotalBudget(&view); err != nil {
		return nil, err
	}
	digest, err := protocol.SessionLedgerDigest(view)
	if err != nil {
		return nil, fmt.Errorf("compute session ledger digest: %w", err)
	}
	view.ContentSHA256 = digest

	pf.LastSeq = nextSeq
	copied := view
	pf.Latest = &copied
	pf.History = append(pf.History, copied)
	if len(pf.History) > maxHistoryEntries {
		pf.History = pf.History[len(pf.History)-maxHistoryEntries:]
	}

	if err := m.saveUnlocked(params.LinkID, pf); err != nil {
		return nil, err
	}
	return &copied, nil
}

func (m *Manager) ledgerFilePath(linkID string) (string, error) {
	if !protocol.IsValidProjectLinkID(linkID) {
		return "", fmt.Errorf("invalid link_id %q", linkID)
	}
	return filepath.Join(m.dir, linkID+".json"), nil
}

func (m *Manager) loadUnlocked(linkID string) (*persistedLedgerFile, error) {
	path, err := m.ledgerFilePath(linkID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &persistedLedgerFile{
				Version:          1,
				LinkID:           linkID,
				VerifiedCommands: []protocol.LedgerCommandRecord{},
				UserDecisions:    []string{},
				UnfinishedItems:  []string{},
				UncertainItems:   []string{},
			}, nil
		}
		return nil, fmt.Errorf("read ledger file: %w", err)
	}
	var pf persistedLedgerFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return nil, fmt.Errorf("decode ledger file: %w", err)
	}
	if pf.LinkID == "" {
		pf.LinkID = linkID
	}
	return &pf, nil
}

func (m *Manager) saveUnlocked(linkID string, pf *persistedLedgerFile) error {
	path, err := m.ledgerFilePath(linkID)
	if err != nil {
		return err
	}
	return state.AtomicWriteJSON(path, pf)
}
