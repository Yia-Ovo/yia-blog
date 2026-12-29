package dto

// AIBridgeCancelReq 只允许用户指定原会话与记录，不接受伪造状态和账号字段。
type AIBridgeCancelReq struct {
	ThreadID string   `json:"thread_id" binding:"required,min=16,max=64"`
	JobIDs   []string `json:"job_ids" binding:"required,min=1,max=20,dive,required,min=16,max=64"`
}

// AIBridgeCancelView 返回确认取消与无法取消的记录，原文与附件由 Jobs 保留。
type AIBridgeCancelView struct {
	Jobs         []AIBridgeJob           `json:"jobs"`
	CancelledIDs []string                `json:"cancelled_ids"`
	NotCancelled []AIBridgeCancelFailure `json:"not_cancelled"`
}

// AIBridgeCancelFailure 使用稳定原因键说明未取消，不暴露其它会话的任务。
type AIBridgeCancelFailure struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}
