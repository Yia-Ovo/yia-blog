package protocol

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// CodeOK 与 blog-server/common/errno.go 中统一响应成功码保持一致。
	CodeOK = 200

	// 执行器标识（与 blog-server/common/consts/ai_project_link.go 1:1 对齐）。
	EngineSol  = "sol"
	EngineCC   = "cc"
	EngineNeon = "neon"

	// 协议能力标识。
	ProtocolAppServer  = "app_server"
	ProtocolStreamJSON = "stream_json"
	ProtocolACP        = "acp"

	// 单写者状态。
	WriterIdle      = "idle"
	WriterRunning   = "running"
	WriterStopping  = "stopping"
	WriterHandedOff = "handed_off"
	WriterUncertain = "uncertain"
	WriterOffline   = "offline"

	// 输入来源。
	SourceMobile   = "mobile"
	SourceTerminal = "terminal"

	// 输入状态。
	InputQueued        = "queued"
	InputClaimed       = "claimed"
	InputRunning       = "running"
	InputCompleted     = "completed"
	InputFailed        = "failed"
	InputUncertain     = "uncertain"
	InputCancelled     = "cancelled"
	InputStaleArchived = "stale_archived"

	// Sol 接力触发原因。
	TriggerEngineUnavailable = "engine_unavailable"
	TriggerExplicitFailure   = "explicit_failure"
	TriggerUserManual        = "user_manual"
	TriggerUncertainResolved = "uncertain_resolved"

	// Sol 接力阶段。
	HandoffRequested       = "requested"
	HandoffAwaitingStopAck = "awaiting_stop_ack"
	HandoffStopConfirmed   = "stop_confirmed"
	HandoffActivated       = "activated"
	HandoffWaitingSol      = "waiting_sol"
	HandoffAborted         = "aborted"

	// 预算上限（与 blog-server/common/consts/ai_project_link.go 对齐）。
	LedgerMaxBytes         = 32 << 10
	LedgerGitFieldMaxBytes = 4096
	LedgerMaxCommands      = 32
	LedgerMaxItems         = 32
	LedgerCommandMaxBytes  = 512
	LedgerItemMaxBytes     = 512
	AnchorMaxRunes         = 128
	WorkspaceLabelMaxRunes = 80
	ContentMaxRunes        = 4000
	AnswerMaxRunes         = 12000
	MessageMaxRunes        = 1000
)

var (
	idPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	workspacePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,64}$`)
	sessionPattern   = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,128}$`)
	hexSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	drivePrefixRegex = regexp.MustCompile(`(?i)(^|[^a-zA-Z0-9])[a-z]:[\\/]`)
)

// Envelope 对应 blog-server/common/gin/response/response.go 的统一 JSON 响应信封。
type Envelope[T any] struct {
	Code   int    `json:"code"`
	Msg    string `json:"msg"`
	ErrMsg string `json:"err_msg"`
	Data   T      `json:"data"`
}

// Capabilities 对应 dto.AIProjectLinkCapabilitiesDTO。
type Capabilities struct {
	Protocol               string `json:"protocol"`
	SupportsResume         bool   `json:"supports_resume"`
	SupportsInterrupt      bool   `json:"supports_interrupt"`
	SupportsAttachments    bool   `json:"supports_attachments"`
	SupportsRemoteApproval bool   `json:"supports_remote_approval"`
}

// LinkView 对应 dto.AIProjectLinkView。
type LinkView struct {
	LinkID               string       `json:"link_id"`
	ProjectID            string       `json:"project_id"`
	WorkspaceID          string       `json:"workspace_id"`
	WorkspaceLabel       string       `json:"workspace_label"`
	Engine               string       `json:"engine"`
	NativeSessionID      string       `json:"native_session_id"`
	InstanceID           string       `json:"instance_id"`
	DeviceID             string       `json:"device_id"`
	Enabled              bool         `json:"enabled"`
	Online               bool         `json:"online"`
	SwitchEpoch          uint64       `json:"switch_epoch"`
	LastAcceptedSequence uint64       `json:"last_accepted_sequence"`
	WriterState          string       `json:"writer_state"`
	AllowSolFallback     bool         `json:"allow_sol_fallback"`
	Capabilities         Capabilities `json:"capabilities"`
	HistoryAnchor        string       `json:"history_anchor,omitempty"`
	LastLedgerSeq        uint64       `json:"last_ledger_seq"`
	CreatedAt            time.Time    `json:"created_at"`
	UpdatedAt            time.Time    `json:"updated_at"`
	LastHeartbeatAt      time.Time    `json:"last_heartbeat_at"`
	DisabledAt           *time.Time   `json:"disabled_at,omitempty"`
}

// InputView 对应 dto.AIProjectLinkInputView。
type InputView struct {
	RequestID       string     `json:"request_id"`
	LinkID          string     `json:"link_id"`
	SwitchEpoch     uint64     `json:"switch_epoch"`
	Sequence        uint64     `json:"sequence"`
	Source          string     `json:"source"`
	Engine          string     `json:"engine"`
	NativeSessionID string     `json:"native_session_id"`
	TurnID          string     `json:"turn_id,omitempty"`
	Content         string     `json:"content"`
	AttachmentIDs   []string   `json:"attachment_ids,omitempty"`
	Status          string     `json:"status"`
	Answer          string     `json:"answer,omitempty"`
	Message         string     `json:"message,omitempty"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// HandoffView 对应 dto.AIProjectLinkHandoffView。
type HandoffView struct {
	HandoffID                 string     `json:"handoff_id"`
	LinkID                    string     `json:"link_id"`
	FromEpoch                 uint64     `json:"from_epoch"`
	ToEpoch                   uint64     `json:"to_epoch"`
	FromEngine                string     `json:"from_engine"`
	FromSessionID             string     `json:"from_session_id"`
	ToEngine                  string     `json:"to_engine"`
	ToSessionID               string     `json:"to_session_id,omitempty"`
	TriggerReason             string     `json:"trigger_reason"`
	Stage                     string     `json:"stage"`
	StopConfirmedAt           *time.Time `json:"stop_confirmed_at,omitempty"`
	StopConfirmedByInstanceID string     `json:"stop_confirmed_by_instance_id,omitempty"`
	LedgerID                  string     `json:"ledger_id,omitempty"`
	LedgerDigest              string     `json:"ledger_digest,omitempty"`
	UncertainInputID          string     `json:"uncertain_input_id,omitempty"`
	CreatedAt                 time.Time  `json:"created_at"`
	UpdatedAt                 time.Time  `json:"updated_at"`
}

// LedgerCommandRecord 对应 dto.AILedgerCommandRecordDTO。
type LedgerCommandRecord struct {
	Command    string    `json:"command"`
	ExitCode   int       `json:"exit_code"`
	Summary    string    `json:"summary"`
	ExecutedAt time.Time `json:"executed_at"`
}

// SessionLedgerView 对应 dto.AISessionLedgerView；绝不包含本机 transcriptPath。
type SessionLedgerView struct {
	LedgerID         string                `json:"ledger_id"`
	LinkID           string                `json:"link_id"`
	Engine           string                `json:"engine"`
	NativeSessionID  string                `json:"native_session_id"`
	SwitchEpoch      uint64                `json:"switch_epoch"`
	LedgerSeq        uint64                `json:"ledger_seq"`
	CapturedAt       time.Time             `json:"captured_at"`
	GitHead          string                `json:"git_head,omitempty"`
	GitBranch        string                `json:"git_branch,omitempty"`
	GitStatusSummary string                `json:"git_status_summary,omitempty"`
	GitDiffStat      string                `json:"git_diff_stat,omitempty"`
	VerifiedCommands []LedgerCommandRecord `json:"verified_commands,omitempty"`
	UserDecisions    []string              `json:"user_decisions,omitempty"`
	UnfinishedItems  []string              `json:"unfinished_items,omitempty"`
	UncertainItems   []string              `json:"uncertain_items,omitempty"`
	TranscriptAnchor string                `json:"transcript_anchor,omitempty"`
	ContentSHA256    string                `json:"content_sha256"`
}

// ---- Device 端 8 条路由请求与响应（与 ai_project_link_dto.go:149-249 1:1 严格对齐） ----

type RegisterReq struct {
	LinkID           string       `json:"link_id,omitempty"`
	ProjectID        string       `json:"project_id"`
	WorkspaceID      string       `json:"workspace_id"`
	WorkspaceLabel   string       `json:"workspace_label"`
	Engine           string       `json:"engine"`
	NativeSessionID  string       `json:"native_session_id"`
	InstanceID       string       `json:"instance_id"`
	AllowSolFallback *bool        `json:"allow_sol_fallback,omitempty"`
	Capabilities     Capabilities `json:"capabilities"`
	HistoryAnchor    string       `json:"history_anchor,omitempty"`
}

type DeviceDisableReq struct {
	LinkID     string `json:"link_id"`
	InstanceID string `json:"instance_id"`
}

type HeartbeatReq struct {
	LinkID       string        `json:"link_id"`
	InstanceID   string        `json:"instance_id"`
	SwitchEpoch  uint64        `json:"switch_epoch"`
	WriterState  string        `json:"writer_state,omitempty"`
	Capabilities *Capabilities `json:"capabilities,omitempty"`
}

type MirrorInputReq struct {
	LinkID      string `json:"link_id"`
	RequestID   string `json:"request_id"`
	InstanceID  string `json:"instance_id"`
	SwitchEpoch uint64 `json:"switch_epoch"`
	Content     string `json:"content"`
	Status      string `json:"status,omitempty"`
	TurnID      string `json:"turn_id,omitempty"`
	Answer      string `json:"answer,omitempty"`
	Message     string `json:"message,omitempty"`
}

type ClaimReq struct {
	LinkID      string `json:"link_id"`
	InstanceID  string `json:"instance_id"`
	SwitchEpoch uint64 `json:"switch_epoch"`
}

type ClaimResp struct {
	Input      *InputView `json:"input,omitempty"`
	Lease      string     `json:"lease,omitempty"`
	LeaseUntil time.Time  `json:"lease_until,omitempty"`
}

type ReportReq struct {
	LinkID      string `json:"link_id"`
	RequestID   string `json:"request_id"`
	InstanceID  string `json:"instance_id"`
	SwitchEpoch uint64 `json:"switch_epoch"`
	Lease       string `json:"lease"`
	Phase       string `json:"phase"`
	TurnID      string `json:"turn_id,omitempty"`
	Answer      string `json:"answer,omitempty"`
	Message     string `json:"message,omitempty"`
}

type ReportResp struct {
	Input         InputView `json:"input"`
	StaleArchived bool      `json:"stale_archived"`
}

type LedgerReq struct {
	InstanceID       string                `json:"instance_id"`
	LedgerID         string                `json:"ledger_id"`
	LinkID           string                `json:"link_id"`
	Engine           string                `json:"engine"`
	NativeSessionID  string                `json:"native_session_id"`
	SwitchEpoch      uint64                `json:"switch_epoch"`
	LedgerSeq        uint64                `json:"ledger_seq"`
	CapturedAt       time.Time             `json:"captured_at"`
	GitHead          string                `json:"git_head,omitempty"`
	GitBranch        string                `json:"git_branch,omitempty"`
	GitStatusSummary string                `json:"git_status_summary,omitempty"`
	GitDiffStat      string                `json:"git_diff_stat,omitempty"`
	VerifiedCommands []LedgerCommandRecord `json:"verified_commands,omitempty"`
	UserDecisions    []string              `json:"user_decisions,omitempty"`
	UnfinishedItems  []string              `json:"unfinished_items,omitempty"`
	UncertainItems   []string              `json:"uncertain_items,omitempty"`
	TranscriptAnchor string                `json:"transcript_anchor,omitempty"`
	ContentSHA256    string                `json:"content_sha256,omitempty"`
}

type AckStopReq struct {
	HandoffID   string `json:"handoff_id"`
	InstanceID  string `json:"instance_id"`
	LedgerID    string `json:"ledger_id,omitempty"`
	SolReady    bool   `json:"sol_ready"`
	ToSessionID string `json:"to_session_id,omitempty"`
}

type AckStopResp struct {
	Handoff HandoffView `json:"handoff"`
	Link    LinkView    `json:"link"`
}

// SessionLedgerDigest 与 blog-server/domain/do/ai_project_link.go:214-284 逐字节一致：
// 空切片序列化为 []，时间转 UTC，不含 ContentSHA256 自身。
func SessionLedgerDigest(ledger SessionLedgerView) (string, error) {
	type commandPayload struct {
		Command    string    `json:"command"`
		ExitCode   int       `json:"exit_code"`
		Summary    string    `json:"summary"`
		ExecutedAt time.Time `json:"executed_at"`
	}
	type ledgerPayload struct {
		LedgerID         string           `json:"ledger_id"`
		LinkID           string           `json:"link_id"`
		Engine           string           `json:"engine"`
		NativeSessionID  string           `json:"native_session_id"`
		SwitchEpoch      uint64           `json:"switch_epoch"`
		LedgerSeq        uint64           `json:"ledger_seq"`
		CapturedAt       time.Time        `json:"captured_at"`
		GitHead          string           `json:"git_head"`
		GitBranch        string           `json:"git_branch"`
		GitStatusSummary string           `json:"git_status_summary"`
		GitDiffStat      string           `json:"git_diff_stat"`
		VerifiedCommands []commandPayload `json:"verified_commands"`
		UserDecisions    []string         `json:"user_decisions"`
		UnfinishedItems  []string         `json:"unfinished_items"`
		UncertainItems   []string         `json:"uncertain_items"`
		TranscriptAnchor string           `json:"transcript_anchor"`
	}
	cmds := make([]commandPayload, 0, len(ledger.VerifiedCommands))
	for _, cmd := range ledger.VerifiedCommands {
		cmds = append(cmds, commandPayload{
			Command:    cmd.Command,
			ExitCode:   cmd.ExitCode,
			Summary:    cmd.Summary,
			ExecutedAt: cmd.ExecutedAt.UTC(),
		})
	}
	decisions := ledger.UserDecisions
	if decisions == nil {
		decisions = []string{}
	}
	unfinished := ledger.UnfinishedItems
	if unfinished == nil {
		unfinished = []string{}
	}
	uncertain := ledger.UncertainItems
	if uncertain == nil {
		uncertain = []string{}
	}
	payload := ledgerPayload{
		LedgerID:         ledger.LedgerID,
		LinkID:           ledger.LinkID,
		Engine:           ledger.Engine,
		NativeSessionID:  ledger.NativeSessionID,
		SwitchEpoch:      ledger.SwitchEpoch,
		LedgerSeq:        ledger.LedgerSeq,
		CapturedAt:       ledger.CapturedAt.UTC(),
		GitHead:          ledger.GitHead,
		GitBranch:        ledger.GitBranch,
		GitStatusSummary: ledger.GitStatusSummary,
		GitDiffStat:      ledger.GitDiffStat,
		VerifiedCommands: cmds,
		UserDecisions:    decisions,
		UnfinishedItems:  unfinished,
		UncertainItems:   uncertain,
		TranscriptAnchor: ledger.TranscriptAnchor,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// LedgerViewToReq 将本地 SessionLedgerView 转换为设备端上传请求。
func LedgerViewToReq(instanceID string, view SessionLedgerView) LedgerReq {
	return LedgerReq{
		InstanceID:       instanceID,
		LedgerID:         view.LedgerID,
		LinkID:           view.LinkID,
		Engine:           view.Engine,
		NativeSessionID:  view.NativeSessionID,
		SwitchEpoch:      view.SwitchEpoch,
		LedgerSeq:        view.LedgerSeq,
		CapturedAt:       view.CapturedAt.UTC(),
		GitHead:          view.GitHead,
		GitBranch:        view.GitBranch,
		GitStatusSummary: view.GitStatusSummary,
		GitDiffStat:      view.GitDiffStat,
		VerifiedCommands: view.VerifiedCommands,
		UserDecisions:    view.UserDecisions,
		UnfinishedItems:  view.UnfinishedItems,
		UncertainItems:   view.UncertainItems,
		TranscriptAnchor: view.TranscriptAnchor,
		ContentSHA256:    view.ContentSHA256,
	}
}

// ContainsLocalPathPattern 与 M1 领域层路径拦截规则保持一致，严禁本机路径进入服务端合同。
func ContainsLocalPathPattern(value string) bool {
	if value == "" {
		return false
	}
	if strings.Contains(value, "..") ||
		strings.Contains(value, "\\") ||
		strings.Contains(value, "/") ||
		strings.Contains(value, ":\\") ||
		strings.Contains(value, ":/") ||
		strings.HasPrefix(value, "~") {
		return true
	}
	return drivePrefixRegex.MatchString(value)
}

func IsValidProjectLinkID(id string) bool {
	return idPattern.MatchString(id)
}

func IsValidWorkspaceID(id string) bool {
	return workspacePattern.MatchString(id) && !ContainsLocalPathPattern(id)
}

func IsValidNativeSessionID(id string) bool {
	return sessionPattern.MatchString(id) && !ContainsLocalPathPattern(id)
}

func IsValidHexSHA256(digest string) bool {
	return hexSHA256Pattern.MatchString(digest)
}

func IsValidWorkspaceLabel(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > WorkspaceLabelMaxRunes {
		return false
	}
	return !ContainsLocalPathPattern(label)
}

func IsValidAnchor(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > AnchorMaxRunes {
		return false
	}
	if ContainsLocalPathPattern(value) {
		return false
	}
	lower := strings.ToLower(value)
	return !strings.Contains(lower, ".jsonl")
}

// NormalizeEngine 将 CLI/Hook 名称与标准引擎名统一为 sol / cc / neon。
func NormalizeEngine(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case EngineSol, "codex":
		return EngineSol, nil
	case EngineCC, "claude":
		return EngineCC, nil
	case EngineNeon, "agy", "antigravity":
		return EngineNeon, nil
	default:
		return "", fmt.Errorf("unsupported engine %q", raw)
	}
}

// DefaultCapabilitiesForEngine 返回各引擎默认能力位，与 M0 冻结方案对齐。
func DefaultCapabilitiesForEngine(engine string) Capabilities {
	switch engine {
	case EngineSol:
		return Capabilities{
			Protocol:               ProtocolAppServer,
			SupportsResume:         true,
			SupportsInterrupt:      true,
			SupportsAttachments:    true,
			SupportsRemoteApproval: true,
		}
	case EngineCC, EngineNeon:
		return Capabilities{
			Protocol:               ProtocolStreamJSON,
			SupportsResume:         true,
			SupportsInterrupt:      true,
			SupportsAttachments:    false,
			SupportsRemoteApproval: true,
		}
	default:
		return Capabilities{Protocol: ProtocolStreamJSON}
	}
}

// GenerateID 生成符合 [a-zA-Z0-9_-]{16,64} 合同约束的随机标识。
func GenerateID(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "id"
	}
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random id: %w", err)
	}
	id := prefix + "_" + hex.EncodeToString(buf)
	if !IsValidProjectLinkID(id) {
		return "", fmt.Errorf("generated id %q violates protocol pattern", id)
	}
	return id, nil
}
