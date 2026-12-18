package ledger

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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

// RedactSecrets 对 Git 摘要、命令输出或决策文本做基础凭据脱敏。
func RedactSecrets(raw string) string {
	if raw == "" {
		return ""
	}
	out := reBearerToken.ReplaceAllString(raw, "$1 [REDACTED]")
	out = reKnownPrefix.ReplaceAllString(out, "[REDACTED]")
	out = reKeyValuePair.ReplaceAllString(out, "$1$2[REDACTED]")
	return out
}

// GitSnapshot 为只读 Git 采集结果。
type GitSnapshot struct {
	Head          string
	Branch        string
	StatusSummary string
	DiffStat      string
}

// GitCollector 抽象只读 Git 采集，便于单测注入或使用真实临时 Git 仓库。
type GitCollector interface {
	Collect(ctx context.Context, workspaceRoot string) (GitSnapshot, error)
}

// ExecGitCollector 使用本机只读 git 命令采集仓库状态（GIT_OPTIONAL_LOCKS=0 + 超时保护）。
type ExecGitCollector struct {
	Timeout time.Duration
}

// Collect 依次只读采集 HEAD / Branch / status --short / diff --stat，单步超时均受限。
func (c *ExecGitCollector) Collect(ctx context.Context, workspaceRoot string) (GitSnapshot, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultGitTimeout
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return GitSnapshot{}, errors.New("workspace root is empty")
	}

	head, err := runGitReadOnly(ctx, timeout, workspaceRoot, "rev-parse", "HEAD")
	if err != nil {
		return GitSnapshot{}, err
	}
	branch, err := runGitReadOnly(ctx, timeout, workspaceRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitSnapshot{}, err
	}
	statusOut, err := runGitReadOnly(ctx, timeout, workspaceRoot, "status", "--short")
	if err != nil {
		return GitSnapshot{}, err
	}
	diffStat, err := runGitReadOnly(ctx, timeout, workspaceRoot, "diff", "--stat")
	if err != nil {
		return GitSnapshot{}, err
	}

	return GitSnapshot{
		Head:          strings.TrimSpace(head),
		Branch:        strings.TrimSpace(branch),
		StatusSummary: strings.TrimRight(statusOut, "\r\n"),
		DiffStat:      strings.TrimRight(diffStat, "\r\n"),
	}, nil
}

func runGitReadOnly(parent context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// 禁止 git status/diff 顺带刷新 .git/index 抢锁，保持严格只读。
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")

	var stdout limitedBuffer
	stdout.limit = maxGitOutputBytes
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s failed: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.buf.String(), nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	remaining := l.limit - l.buf.Len()
	if remaining <= 0 {
		return origLen, nil
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	_, _ = l.buf.Write(p)
	return origLen, nil
}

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

// SanitizeTranscriptAnchor 校验逻辑锚点，严禁携带本机路径、目录穿越或 .jsonl 文件名。
func SanitizeTranscriptAnchor(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !protocol.IsValidAnchor(raw) {
		return "", fmt.Errorf("%w: %q", ErrInvalidAnchor, raw)
	}
	return raw, nil
}

// ComputeTranscriptAnchorFromFile 在本机统计 transcript 行数，仅返回逻辑位置 "line:<N>"。
func ComputeTranscriptAnchorFromFile(localTranscriptPath string) string {
	localTranscriptPath = strings.TrimSpace(localTranscriptPath)
	if localTranscriptPath == "" {
		return ""
	}
	f, err := os.Open(localTranscriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	reader := bufio.NewReader(io.LimitReader(f, 16<<20))
	lines := 0
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			lines++
		}
		if err != nil {
			break
		}
	}
	if lines == 0 {
		return "line:0"
	}
	return fmt.Sprintf("line:%d", lines)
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

func appendLimitedCommands(existing, incoming []protocol.LedgerCommandRecord, maxCount int) []protocol.LedgerCommandRecord {
	out := cloneCommands(existing)
	for _, rec := range incoming {
		cmd := strings.TrimSpace(RedactSecrets(rec.Command))
		if cmd == "" {
			continue
		}
		execAt := rec.ExecutedAt
		if execAt.IsZero() {
			execAt = time.Now().UTC()
		} else {
			execAt = execAt.UTC()
		}
		out = append(out, protocol.LedgerCommandRecord{
			Command:    truncateUTF8Bytes(cmd, protocol.LedgerCommandMaxBytes, "..."),
			ExitCode:   rec.ExitCode,
			Summary:    truncateUTF8Bytes(strings.TrimSpace(RedactSecrets(rec.Summary)), protocol.LedgerCommandMaxBytes, "..."),
			ExecutedAt: execAt,
		})
	}
	if len(out) > maxCount {
		out = out[len(out)-maxCount:]
	}
	return out
}

func appendLimitedStrings(existing, incoming []string, maxCount, maxBytes int) []string {
	out := cloneStrings(existing)
	for _, item := range incoming {
		cleaned := strings.TrimSpace(RedactSecrets(item))
		if cleaned == "" {
			continue
		}
		cleaned = truncateUTF8Bytes(cleaned, maxBytes, "...")
		// 避免连续写入完全相同的重复条目。
		if len(out) > 0 && out[len(out)-1] == cleaned {
			continue
		}
		out = append(out, cleaned)
	}
	if len(out) > maxCount {
		out = out[len(out)-maxCount:]
	}
	return out
}

func cloneCommands(in []protocol.LedgerCommandRecord) []protocol.LedgerCommandRecord {
	out := make([]protocol.LedgerCommandRecord, len(in))
	copy(out, in)
	return out
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// enforceTotalBudget 确保单条 SessionLedger 序列化后总字节数严格 <= 32 KiB（含 64 字节摘要预留）。
func enforceTotalBudget(view *protocol.SessionLedgerView) error {
	// 预留固定 64 字符 ContentSHA256 空间进行预算测算。
	probe := *view
	probe.ContentSHA256 = strings.Repeat("0", 64)

	withinBudget := func() (bool, error) {
		probe = *view
		probe.ContentSHA256 = strings.Repeat("0", 64)
		raw, err := json.Marshal(probe)
		if err != nil {
			return false, err
		}
		return len(raw) <= protocol.LedgerMaxBytes, nil
	}

	ok, err := withinBudget()
	if err != nil || ok {
		return err
	}

	// 1. 优先裁剪较长的 GitDiffStat 与 GitStatusSummary。
	for _, limit := range []int{2048, 1024, 512, 256} {
		view.GitDiffStat = truncateUTF8Bytes(view.GitDiffStat, limit, truncationSuffix)
		view.GitStatusSummary = truncateUTF8Bytes(view.GitStatusSummary, limit, truncationSuffix)
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}

	// 2. 再按从旧到新裁剪命令记录与待办列表（尽量保留最近的用户原话决策）。
	for len(view.VerifiedCommands) > 0 {
		view.VerifiedCommands = view.VerifiedCommands[1:]
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}
	for len(view.UnfinishedItems) > 0 || len(view.UncertainItems) > 0 {
		if len(view.UnfinishedItems) > 0 {
			view.UnfinishedItems = view.UnfinishedItems[1:]
		}
		if len(view.UncertainItems) > 0 {
			view.UncertainItems = view.UncertainItems[1:]
		}
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}
	for len(view.UserDecisions) > 0 {
		view.UserDecisions = view.UserDecisions[1:]
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}

	view.GitDiffStat = ""
	view.GitStatusSummary = ""
	ok, err = withinBudget()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("session ledger exceeds 32KiB budget even after trimming")
	}
	return nil
}

// truncateUTF8Bytes 按 UTF-8 字符边界安全截断字符串，保证结果字节长度 <= maxBytes。
func truncateUTF8Bytes(s string, maxBytes int, suffix string) string {
	if maxBytes <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if len(suffix) >= maxBytes {
		suffix = ""
	}
	target := maxBytes - len(suffix)
	cut := 0
	for i := range s {
		if i > target {
			break
		}
		cut = i
	}
	// 处理单字符即超过 target 的边界情况。
	if cut == 0 {
		_, size := utf8.DecodeRuneInString(s)
		if size <= target {
			cut = size
		}
	}
	return s[:cut] + suffix
}
