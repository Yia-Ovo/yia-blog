package model

import "time"

// AIProjectLinkStateModel 是独立项目双端互通文件的持久化结构（Version=1），
// 仅在受控私有目录原子落盘，与旧 AIBridgeModel 完全隔离。
type AIProjectLinkStateModel struct {
	Version  int                         `json:"version"`
	AdminID  uint64                      `json:"admin_id"`
	Links    []AIProjectLinkModel        `json:"links"`
	Inputs   []AIProjectLinkInputModel   `json:"inputs"`
	Handoffs []AIProjectLinkHandoffModel `json:"handoffs"`
	Ledgers  []AISessionLedgerModel      `json:"ledgers"`
}

type AIProjectLinkCapabilitiesModel struct {
	Protocol               string `json:"protocol"`
	SupportsResume         bool   `json:"supports_resume"`
	SupportsInterrupt      bool   `json:"supports_interrupt"`
	SupportsAttachments    bool   `json:"supports_attachments"`
	SupportsRemoteApproval bool   `json:"supports_remote_approval"`
}

type AIProjectLinkModel struct {
	LinkID               string                         `json:"link_id"`
	AdminID              uint64                         `json:"admin_id"`
	ProjectID            string                         `json:"project_id"`
	WorkspaceID          string                         `json:"workspace_id"`
	WorkspaceLabel       string                         `json:"workspace_label"`
	Engine               string                         `json:"engine"`
	NativeSessionID      string                         `json:"native_session_id"`
	InstanceID           string                         `json:"instance_id"`
	DeviceID             string                         `json:"device_id"`
	Enabled              bool                           `json:"enabled"`
	SwitchEpoch          uint64                         `json:"switch_epoch"`
	LastAcceptedSequence uint64                         `json:"last_accepted_sequence"`
	WriterState          string                         `json:"writer_state"`
	AllowSolFallback     bool                           `json:"allow_sol_fallback"`
	Capabilities         AIProjectLinkCapabilitiesModel `json:"capabilities"`
	HistoryAnchor        string                         `json:"history_anchor,omitempty"`
	LastLedgerSeq        uint64                         `json:"last_ledger_seq"`
	CreatedAt            time.Time                      `json:"created_at"`
	UpdatedAt            time.Time                      `json:"updated_at"`
	LastHeartbeatAt      time.Time                      `json:"last_heartbeat_at"`
	DisabledAt           *time.Time                     `json:"disabled_at,omitempty"`
}

type AIProjectLinkInputModel struct {
	RequestID       string     `json:"request_id"`
	LinkID          string     `json:"link_id"`
	AdminID         uint64     `json:"admin_id"`
	SwitchEpoch     uint64     `json:"switch_epoch"`
	Sequence        uint64     `json:"sequence"`
	Source          string     `json:"source"`
	Engine          string     `json:"engine"`
	NativeSessionID string     `json:"native_session_id"`
	TurnID          string     `json:"turn_id,omitempty"`
	Content         string     `json:"content"`
	AttachmentIDs   []string   `json:"attachment_ids,omitempty"`
	Status          string     `json:"status"`
	Lease           string     `json:"lease,omitempty"`
	LeaseUntil      time.Time  `json:"lease_until,omitempty"`
	Answer          string     `json:"answer,omitempty"`
	Message         string     `json:"message,omitempty"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type AIProjectLinkHandoffModel struct {
	HandoffID                 string     `json:"handoff_id"`
	LinkID                    string     `json:"link_id"`
	AdminID                   uint64     `json:"admin_id"`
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

type AILedgerCommandRecordModel struct {
	Command    string    `json:"command"`
	ExitCode   int       `json:"exit_code"`
	Summary    string    `json:"summary"`
	ExecutedAt time.Time `json:"executed_at"`
}

type AISessionLedgerModel struct {
	LedgerID         string                       `json:"ledger_id"`
	LinkID           string                       `json:"link_id"`
	Engine           string                       `json:"engine"`
	NativeSessionID  string                       `json:"native_session_id"`
	SwitchEpoch      uint64                       `json:"switch_epoch"`
	LedgerSeq        uint64                       `json:"ledger_seq"`
	CapturedAt       time.Time                    `json:"captured_at"`
	GitHead          string                       `json:"git_head,omitempty"`
	GitBranch        string                       `json:"git_branch,omitempty"`
	GitStatusSummary string                       `json:"git_status_summary,omitempty"`
	GitDiffStat      string                       `json:"git_diff_stat,omitempty"`
	VerifiedCommands []AILedgerCommandRecordModel `json:"verified_commands,omitempty"`
	UserDecisions    []string                     `json:"user_decisions,omitempty"`
	UnfinishedItems  []string                     `json:"unfinished_items,omitempty"`
	UncertainItems   []string                     `json:"uncertain_items,omitempty"`
	TranscriptAnchor string                       `json:"transcript_anchor,omitempty"`
	ContentSHA256    string                       `json:"content_sha256"`
}
