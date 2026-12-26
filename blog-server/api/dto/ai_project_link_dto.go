package dto

import "time"

// AIProjectLinkCapabilitiesDTO 描述本机实测协商出的执行器能力位。
type AIProjectLinkCapabilitiesDTO struct {
	Protocol               string `json:"protocol" binding:"required,oneof=app_server stream_json acp"`
	SupportsResume         bool   `json:"supports_resume"`
	SupportsInterrupt      bool   `json:"supports_interrupt"`
	SupportsAttachments    bool   `json:"supports_attachments"`
	SupportsRemoteApproval bool   `json:"supports_remote_approval"`
}

// AIProjectLinkView 为对外展示视图，不包含任何设备密钥、租约或本机文件系统路径。
type AIProjectLinkView struct {
	LinkID               string                       `json:"link_id"`
	ProjectID            string                       `json:"project_id"`
	WorkspaceID          string                       `json:"workspace_id"`
	WorkspaceLabel       string                       `json:"workspace_label"`
	Engine               string                       `json:"engine"`
	NativeSessionID      string                       `json:"native_session_id"`
	InstanceID           string                       `json:"instance_id"`
	DeviceID             string                       `json:"device_id"`
	Enabled              bool                         `json:"enabled"`
	Online               bool                         `json:"online"`
	SwitchEpoch          uint64                       `json:"switch_epoch"`
	LastAcceptedSequence uint64                       `json:"last_accepted_sequence"`
	WriterState          string                       `json:"writer_state"`
	AllowSolFallback     bool                         `json:"allow_sol_fallback"`
	Capabilities         AIProjectLinkCapabilitiesDTO `json:"capabilities"`
	HistoryAnchor        string                       `json:"history_anchor,omitempty"`
	LastLedgerSeq        uint64                       `json:"last_ledger_seq"`
	CreatedAt            time.Time                    `json:"created_at"`
	UpdatedAt            time.Time                    `json:"updated_at"`
	LastHeartbeatAt      time.Time                    `json:"last_heartbeat_at"`
	DisabledAt           *time.Time                   `json:"disabled_at,omitempty"`
}

// AIProjectLinkInputView 严格剥离 Lease 与 LeaseUntil，网页端永远不可见执行租约。
type AIProjectLinkInputView struct {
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

// AIProjectLinkHandoffView 展示停写门禁与向 Sol 接力的状态轨迹。
type AIProjectLinkHandoffView struct {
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

type AILedgerCommandRecordDTO struct {
	Command    string    `json:"command" binding:"required,max=512"`
	ExitCode   int       `json:"exit_code"`
	Summary    string    `json:"summary" binding:"max=512"`
	ExecutedAt time.Time `json:"executed_at"`
}

// AISessionLedgerView 仅暴露逻辑锚点与受控摘要，绝不包含本机 transcriptPath。
type AISessionLedgerView struct {
	LedgerID         string                     `json:"ledger_id"`
	LinkID           string                     `json:"link_id"`
	Engine           string                     `json:"engine"`
	NativeSessionID  string                     `json:"native_session_id"`
	SwitchEpoch      uint64                     `json:"switch_epoch"`
	LedgerSeq        uint64                     `json:"ledger_seq"`
	CapturedAt       time.Time                  `json:"captured_at"`
	GitHead          string                     `json:"git_head,omitempty"`
	GitBranch        string                     `json:"git_branch,omitempty"`
	GitStatusSummary string                     `json:"git_status_summary,omitempty"`
	GitDiffStat      string                     `json:"git_diff_stat,omitempty"`
	VerifiedCommands []AILedgerCommandRecordDTO `json:"verified_commands,omitempty"`
	UserDecisions    []string                   `json:"user_decisions,omitempty"`
	UnfinishedItems  []string                   `json:"unfinished_items,omitempty"`
	UncertainItems   []string                   `json:"uncertain_items,omitempty"`
	TranscriptAnchor string                     `json:"transcript_anchor,omitempty"`
	ContentSHA256    string                     `json:"content_sha256"`
}

// ---- Admin 端请求与响应 ----

type AIProjectLinkListResp struct {
	Links []AIProjectLinkView `json:"links"`
}

type AIProjectLinkDetailReq struct {
	LinkID string `form:"link_id" binding:"required,min=16,max=64"`
}

type AIProjectLinkDetailResp struct {
	Link         AIProjectLinkView          `json:"link"`
	Inputs       []AIProjectLinkInputView   `json:"inputs"`
	Handoffs     []AIProjectLinkHandoffView `json:"handoffs"`
	LatestLedger *AISessionLedgerView       `json:"latest_ledger,omitempty"`
}

type AIProjectLinkAdminDisableReq struct {
	LinkID string `json:"link_id" binding:"required,min=16,max=64"`
}

type AIProjectLinkAdminDeleteReq struct {
	LinkID string `json:"link_id" binding:"required,min=16,max=64"`
}

type AIProjectLinkAdminDeleteResp struct {
	Deleted bool `json:"deleted"`
}

type AIProjectLinkSendReq struct {
	LinkID        string   `json:"link_id" binding:"required,min=16,max=64"`
	RequestID     string   `json:"request_id" binding:"required,min=16,max=64"`
	Content       string   `json:"content" binding:"max=4000"`
	AttachmentIDs []string `json:"attachment_ids" binding:"max=3,dive,required,min=16,max=64"`
}

type AIProjectLinkReviewReq struct {
	LinkID    string `json:"link_id" binding:"required,min=16,max=64"`
	RequestID string `json:"request_id" binding:"required,min=16,max=64"`
}

type AIProjectLinkHandoffSolReq struct {
	LinkID             string `json:"link_id" binding:"required,min=16,max=64"`
	TriggerReason      string `json:"trigger_reason" binding:"required,oneof=engine_unavailable explicit_failure user_manual uncertain_resolved"`
	TargetSolSessionID string `json:"target_sol_session_id" binding:"omitempty,min=8,max=128"`
}

// ---- Device 端请求与响应 ----

type AIProjectLinkRegisterReq struct {
	LinkID           string                       `json:"link_id" binding:"omitempty,min=16,max=64"`
	ProjectID        string                       `json:"project_id" binding:"required,max=64"`
	WorkspaceID      string                       `json:"workspace_id" binding:"required,min=8,max=64"`
	WorkspaceLabel   string                       `json:"workspace_label" binding:"required,max=80"`
	Engine           string                       `json:"engine" binding:"required,oneof=sol cc neon"`
	NativeSessionID  string                       `json:"native_session_id" binding:"required,min=8,max=128"`
	InstanceID       string                       `json:"instance_id" binding:"required,min=16,max=64"`
	AllowSolFallback *bool                        `json:"allow_sol_fallback"`
	Capabilities     AIProjectLinkCapabilitiesDTO `json:"capabilities" binding:"required"`
	HistoryAnchor    string                       `json:"history_anchor" binding:"max=128"`
}

type AIProjectLinkDeviceDisableReq struct {
	LinkID     string `json:"link_id" binding:"required,min=16,max=64"`
	InstanceID string `json:"instance_id" binding:"required,min=16,max=64"`
}

type AIProjectLinkHeartbeatReq struct {
	LinkID       string                        `json:"link_id" binding:"required,min=16,max=64"`
	InstanceID   string                        `json:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch  uint64                        `json:"switch_epoch" binding:"required,min=1"`
	WriterState  string                        `json:"writer_state" binding:"omitempty,oneof=idle running stopping uncertain offline"`
	Capabilities *AIProjectLinkCapabilitiesDTO `json:"capabilities"`
}

type AIProjectLinkMirrorInputReq struct {
	LinkID      string `json:"link_id" binding:"required,min=16,max=64"`
	RequestID   string `json:"request_id" binding:"required,min=16,max=64"`
	InstanceID  string `json:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch uint64 `json:"switch_epoch" binding:"required,min=1"`
	Content     string `json:"content" binding:"required,max=4000"`
	Status      string `json:"status" binding:"omitempty,oneof=queued running completed failed uncertain cancelled"`
	TurnID      string `json:"turn_id" binding:"max=128"`
	Answer      string `json:"answer" binding:"max=12000"`
	Message     string `json:"message" binding:"max=1000"`
}

type AIProjectLinkClaimReq struct {
	LinkID      string `json:"link_id" binding:"required,min=16,max=64"`
	InstanceID  string `json:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch uint64 `json:"switch_epoch" binding:"required,min=1"`
}

// AIProjectLinkClaimResp 仅面向已鉴权本机控制端返回执行租约。
type AIProjectLinkClaimResp struct {
	Input      *AIProjectLinkInputView `json:"input,omitempty"`
	Lease      string                  `json:"lease,omitempty"`
	LeaseUntil time.Time               `json:"lease_until,omitempty"`
}

type AIProjectLinkReportReq struct {
	LinkID      string `json:"link_id" binding:"required,min=16,max=64"`
	RequestID   string `json:"request_id" binding:"required,min=16,max=64"`
	InstanceID  string `json:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch uint64 `json:"switch_epoch" binding:"required,min=1"`
	Lease       string `json:"lease" binding:"required,max=128"`
	Phase       string `json:"phase" binding:"required,oneof=running completed failed uncertain cancelled"`
	TurnID      string `json:"turn_id" binding:"max=128"`
	Answer      string `json:"answer" binding:"max=12000"`
	Message     string `json:"message" binding:"max=1000"`
}

type AIProjectLinkReportResp struct {
	Input         AIProjectLinkInputView `json:"input"`
	StaleArchived bool                   `json:"stale_archived"`
}

type AIProjectLinkLedgerReq struct {
	InstanceID       string                     `json:"instance_id" binding:"required,min=16,max=64"`
	LedgerID         string                     `json:"ledger_id" binding:"required,min=16,max=64"`
	LinkID           string                     `json:"link_id" binding:"required,min=16,max=64"`
	Engine           string                     `json:"engine" binding:"required,oneof=sol cc neon"`
	NativeSessionID  string                     `json:"native_session_id" binding:"required,min=8,max=128"`
	SwitchEpoch      uint64                     `json:"switch_epoch" binding:"required,min=1"`
	LedgerSeq        uint64                     `json:"ledger_seq" binding:"required,min=1"`
	CapturedAt       time.Time                  `json:"captured_at"`
	GitHead          string                     `json:"git_head" binding:"max=64"`
	GitBranch        string                     `json:"git_branch" binding:"max=128"`
	GitStatusSummary string                     `json:"git_status_summary" binding:"max=4096"`
	GitDiffStat      string                     `json:"git_diff_stat" binding:"max=4096"`
	VerifiedCommands []AILedgerCommandRecordDTO `json:"verified_commands" binding:"max=32,dive"`
	UserDecisions    []string                   `json:"user_decisions" binding:"max=32,dive,max=512"`
	UnfinishedItems  []string                   `json:"unfinished_items" binding:"max=32,dive,max=512"`
	UncertainItems   []string                   `json:"uncertain_items" binding:"max=32,dive,max=512"`
	TranscriptAnchor string                     `json:"transcript_anchor" binding:"max=128"`
	ContentSHA256    string                     `json:"content_sha256" binding:"omitempty,len=64"`
}

type AIProjectLinkAckStopReq struct {
	HandoffID   string `json:"handoff_id" binding:"required,min=16,max=64"`
	InstanceID  string `json:"instance_id" binding:"required,min=16,max=64"`
	LedgerID    string `json:"ledger_id" binding:"omitempty,min=16,max=64"`
	SolReady    bool   `json:"sol_ready"`
	ToSessionID string `json:"to_session_id" binding:"omitempty,min=8,max=128"`
}

type AIProjectLinkAckStopResp struct {
	Handoff AIProjectLinkHandoffView `json:"handoff"`
	Link    AIProjectLinkView        `json:"link"`
}
