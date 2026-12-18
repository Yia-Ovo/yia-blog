package realtime

import "time"

const (
	// 设备端上行事件（严格对齐 blog-server/domain/service/ai_project_link_realtime_domain_service.go）。
	EventStreamDelta     = "stream_delta"
	EventToolEvent       = "tool_event"
	EventApprovalRequest = "approval_request"
	EventWriterState     = "writer_state"
	EventPing            = "ping"

	// 服务端下行事件。
	EventPong             = "pong"
	EventInputQueued      = "input_queued"
	EventHandoffRequested = "handoff_requested"
	EventHandoffStage     = "handoff_stage"
	EventApprovalDecision = "approval_decision"

	// 审批决策常量。
	DecisionAllow = "allow"
	DecisionDeny  = "deny"

	// 文本长度上限（与 blog-server/domain/do/ai_project_link_realtime.go 对齐）。
	MaxDeltaRunes       = 4096
	MaxToolSummaryRunes = 1000
	MaxToolNameRunes    = 80
	MaxApprovalTTL      = 5 * time.Minute
)

// Event 与服务端 do.ProjectLinkRealtimeEvent 1:1 字段对齐（含 M3A.5 handoff_id / to_session_id）。
// 服务端帧解码开启了 DisallowUnknownFields，字段名与 omitempty/omitzero 语义必须严格匹配。
type Event struct {
	Type        string    `json:"type"`
	LinkID      string    `json:"link_id"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	TS          time.Time `json:"ts"`
	RequestID   string    `json:"request_id,omitempty"`
	ApprovalID  string    `json:"approval_id,omitempty"`
	HandoffID   string    `json:"handoff_id,omitempty"`
	ToSessionID string    `json:"to_session_id,omitempty"`
	Delta       string    `json:"delta,omitempty"`
	ToolName    string    `json:"tool_name,omitempty"`
	ToolSummary string    `json:"tool_summary,omitempty"`
	WriterState string    `json:"writer_state,omitempty"`
	Stage       string    `json:"stage,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
}

// BindingInfo 描述建立 WS 出站隧道所需的现行会话身份与 Fencing Epoch。
type BindingInfo struct {
	LinkID      string
	InstanceID  string
	SwitchEpoch uint64
}
