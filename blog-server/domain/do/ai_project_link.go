package do

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// ProjectLinkState 属于指定资料所有者的独立项目双端互通状态（Version=1），
// 与旧 AIBridgeState 物理隔离，不修改旧桥接文件格式。
type ProjectLinkState struct {
	Version  int
	AdminID  uint64
	Links    []ProjectLink
	Inputs   []ProjectLinkInput
	Handoffs []ProjectLinkHandoff
	Ledgers  []SessionLedger
}

// ProjectLinkCapabilities 描述本机实测协商出的执行器能力位。
type ProjectLinkCapabilities struct {
	Protocol               string
	SupportsResume         bool
	SupportsInterrupt      bool
	SupportsAttachments    bool
	SupportsRemoteApproval bool
}

// ProjectLink 表示一个已显式开启或已关闭的精确会话绑定与单写者主状态。
// AdminID 与 DeviceID 由鉴权与领域规则强制绑定，WorkspaceID 为逻辑标识而非本机路径。
type ProjectLink struct {
	LinkID               string
	AdminID              uint64
	ProjectID            string
	WorkspaceID          string
	WorkspaceLabel       string
	Engine               string
	NativeSessionID      string
	InstanceID           string
	DeviceID             string
	Enabled              bool
	SwitchEpoch          uint64
	LastAcceptedSequence uint64
	WriterState          string
	AllowSolFallback     bool
	Capabilities         ProjectLinkCapabilities
	HistoryAnchor        string
	LastLedgerSeq        uint64
	CreatedAt            time.Time
	UpdatedAt            time.Time
	LastHeartbeatAt      time.Time
	DisabledAt           *time.Time // nil 表示未关闭；非 nil 记录显式关闭时间。
}

// ProjectLinkInput 表示进入同一串行时间线的双端有序输入与幂等回执。
// Lease / LeaseUntil 为本机执行租约，网页 DTO 必须严格隐藏。
// ReviewedAt 仅在 uncertain 态由所有者显式核对后置非空；未核对前阻塞同 LinkID 后续任务。
type ProjectLinkInput struct {
	RequestID       string
	LinkID          string
	AdminID         uint64
	SwitchEpoch     uint64
	Sequence        uint64
	Source          string
	Engine          string
	NativeSessionID string
	TurnID          string
	Content         string
	AttachmentIDs   []string
	Status          string
	Lease           string
	LeaseUntil      time.Time
	Answer          string
	Message         string
	ReviewedAt      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ProjectLinkHandoff 记录停写门禁与向 Sol 受控接力的状态机轨迹。
// StopConfirmedAt 为 nil 时禁止推进 SwitchEpoch 或激活 Sol。
type ProjectLinkHandoff struct {
	HandoffID                 string
	LinkID                    string
	AdminID                   uint64
	FromEpoch                 uint64
	ToEpoch                   uint64
	FromEngine                string
	FromSessionID             string
	ToEngine                  string
	ToSessionID               string
	TriggerReason             string
	Stage                     string
	StopConfirmedAt           *time.Time
	StopConfirmedByInstanceID string
	LedgerID                  string
	LedgerDigest              string
	UncertainInputID          string
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// LedgerCommandRecord 记录一次真实执行过的验证命令及其退出码。
type LedgerCommandRecord struct {
	Command    string
	ExitCode   int
	Summary    string
	ExecutedAt time.Time
}

// SessionLedger 为常驻增量黑匣子快照；原始本机 transcriptPath 仅留存本机，不进入服务端或网页 DTO。
type SessionLedger struct {
	LedgerID         string
	LinkID           string
	Engine           string
	NativeSessionID  string
	SwitchEpoch      uint64
	LedgerSeq        uint64
	CapturedAt       time.Time
	GitHead          string
	GitBranch        string
	GitStatusSummary string
	GitDiffStat      string
	VerifiedCommands []LedgerCommandRecord
	UserDecisions    []string
	UnfinishedItems  []string
	UncertainItems   []string
	TranscriptAnchor string
	ContentSHA256    string
}

// ProjectLinkDetail 汇总单个绑定的有序输入队列、接力历史与最新黑匣子摘要。
type ProjectLinkDetail struct {
	Link         ProjectLink
	Inputs       []ProjectLinkInput
	Handoffs     []ProjectLinkHandoff
	LatestLedger *SessionLedger
}

// ProjectLinkRegisterParams 承载设备注册或同实例幂等重入的参数。
type ProjectLinkRegisterParams struct {
	LinkID           string
	ProjectID        string
	WorkspaceID      string
	WorkspaceLabel   string
	Engine           string
	NativeSessionID  string
	InstanceID       string
	AllowSolFallback *bool // nil 默认 true；显式 false 时关闭一键转 Sol 策略。
	Capabilities     ProjectLinkCapabilities
	HistoryAnchor    string
}

// ProjectLinkHeartbeatParams 承载本机控制端心跳参数。
type ProjectLinkHeartbeatParams struct {
	LinkID       string
	InstanceID   string
	SwitchEpoch  uint64
	WriterState  string
	Capabilities *ProjectLinkCapabilities
}

// ProjectLinkMirrorInputParams 承载终端本地发起输入的镜像记录参数。
type ProjectLinkMirrorInputParams struct {
	LinkID      string
	RequestID   string
	InstanceID  string
	SwitchEpoch uint64
	Content     string
	Status      string
	TurnID      string
	Answer      string
	Message     string
}

// ProjectLinkClaimParams 承载本机领取待执行输入的参数。
type ProjectLinkClaimParams struct {
	LinkID      string
	InstanceID  string
	SwitchEpoch uint64
}

// ProjectLinkReportParams 承载本机上报输入执行阶段的参数。
type ProjectLinkReportParams struct {
	LinkID      string
	RequestID   string
	InstanceID  string
	SwitchEpoch uint64
	Lease       string
	Phase       string
	TurnID      string
	Answer      string
	Message     string
}

// ProjectLinkHandoffRequestParams 承载网页端发起向 Sol 受控接力的参数。
type ProjectLinkHandoffRequestParams struct {
	LinkID             string
	TriggerReason      string
	TargetSolSessionID string
}

// ProjectLinkAckStopParams 承载本机停写确认与两段式 Sol 激活参数。
type ProjectLinkAckStopParams struct {
	HandoffID   string
	InstanceID  string
	LedgerID    string
	SolReady    bool
	ToSessionID string
}

// SessionLedgerDigest 计算结构化黑匣子内容的规范 SHA-256 摘要（不含 ContentSHA256 自身）。
func SessionLedgerDigest(ledger SessionLedger) (string, error) {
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
