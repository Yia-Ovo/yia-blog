package dto

import "time"

type AIProjectLinkRealtimeReq struct {
	LinkID      string `form:"link_id" binding:"required,min=16,max=64"`
	InstanceID  string `form:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch uint64 `form:"switch_epoch" binding:"required,min=1"`
}

type AIProjectLinkApprovalReq struct {
	LinkID     string `json:"link_id" binding:"required,min=16,max=64"`
	ApprovalID string `json:"approval_id" binding:"required,min=16,max=64"`
	Decision   string `json:"decision" binding:"required,oneof=allow deny"`
	Reason     string `json:"reason" binding:"max=1000"`
}

// AIProjectLinkApprovalView 明确列出手机可见字段，不导出内部设备或凭据身份。
type AIProjectLinkApprovalView struct {
	ApprovalID  string    `json:"approval_id"`
	RequestID   string    `json:"request_id"`
	LinkID      string    `json:"link_id"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	ToolName    string    `json:"tool_name"`
	ToolSummary string    `json:"tool_summary"`
	Status      string    `json:"status"`
	Decision    string    `json:"decision,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ResolvedAt  time.Time `json:"resolved_at,omitzero"`
}

type AIProjectLinkRealtimeSnapshot struct {
	Link             AIProjectLinkView           `json:"link"`
	PendingApprovals []AIProjectLinkApprovalView `json:"pending_approvals"`
}
