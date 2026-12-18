package do

import "time"

const (
	ProjectLinkApprovalPending  = "pending"
	ProjectLinkApprovalResolved = "resolved"
	ProjectLinkApprovalExpired  = "expired"
	ProjectLinkApprovalAllow    = "allow"
	ProjectLinkApprovalDeny     = "deny"

	ProjectLinkRealtimeMaxApprovals = 64
	ProjectLinkRealtimeMaxDelta     = 4096
	ProjectLinkRealtimeMaxSummary   = 1000
	ProjectLinkRealtimeApprovalTTL  = 5 * time.Minute
)

// ProjectLinkRealtimeBinding 精确绑定现行资料所有者、设备、实例和执行版本。
// 只供服务端内部使用，不承载 Bearer Token 或本机文件路径。
type ProjectLinkRealtimeBinding struct {
	AdminID                      uint64
	LinkID, DeviceID, InstanceID string
	SwitchEpoch                  uint64
}

// ProjectLinkRealtimeEvent 使用固定字段传输实时事件，拒绝任意工具参数或路径数据。
type ProjectLinkRealtimeEvent struct {
	HandoffID   string    `json:"handoff_id,omitempty"`
	ToSessionID string    `json:"to_session_id,omitempty"`
	Type        string    `json:"type"`
	LinkID      string    `json:"link_id"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	TS          time.Time `json:"ts"`
	RequestID   string    `json:"request_id,omitempty"`
	ApprovalID  string    `json:"approval_id,omitempty"`
	Delta       string    `json:"delta,omitempty"`
	ToolName    string    `json:"tool_name,omitempty"`
	ToolSummary string    `json:"tool_summary,omitempty"`
	WriterState string    `json:"writer_state,omitempty"`
	Stage       string    `json:"stage,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
}

// ProjectLinkApproval 记录一次 PreToolUse 决策；设备和实例身份不得出现在手机响应中。
type ProjectLinkApproval struct {
	ApprovalID  string    `json:"approval_id"`
	RequestID   string    `json:"request_id"`
	LinkID      string    `json:"link_id"`
	InstanceID  string    `json:"-"`
	DeviceID    string    `json:"-"`
	ToolName    string    `json:"tool_name"`
	ToolSummary string    `json:"tool_summary"`
	Status      string    `json:"status"`
	Decision    string    `json:"decision,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	AdminID     uint64    `json:"-"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ResolvedAt  time.Time `json:"resolved_at,omitzero"`
}

// ProjectLinkRealtimeState 属于一段互通会话的有界内存审批状态，不改写 M1 文件。
type ProjectLinkRealtimeState struct {
	Binding   ProjectLinkRealtimeBinding
	Approvals []ProjectLinkApproval
}
