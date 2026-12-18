package do

import "time"

// IsExpired 表示未决审批已到截止时间；已决审批仍保留幂等结果，不重新过期。
func (a ProjectLinkApproval) IsExpired(now time.Time) bool {
	return a.Status == ProjectLinkApprovalPending && !a.ExpiresAt.After(now)
}

// Expire 将未决审批失效为 deny，并返回唯一的公开失效事件。
// 实例撤销或停写时可提前失效；已经完成的决议不能被重复撤销或重置时间。
func (a *ProjectLinkApproval) Expire(now time.Time, reason string) ProjectLinkRealtimeEvent {
	if a == nil || a.Status != ProjectLinkApprovalPending {
		return ProjectLinkRealtimeEvent{}
	}
	a.Status = ProjectLinkApprovalExpired
	a.Decision = ProjectLinkApprovalDeny
	a.Reason = reason
	a.ResolvedAt = now
	return ProjectLinkRealtimeEvent{
		Type: "approval_resolved", LinkID: a.LinkID, SwitchEpoch: a.SwitchEpoch,
		TS: now, ApprovalID: a.ApprovalID, RequestID: a.RequestID,
		Decision: a.Decision, Reason: a.Reason, ExpiresAt: a.ExpiresAt,
	}
}

// CanPrune 只在已决记录度过保留窗口后允许回收，不清理仍在等待的审批。
func (a ProjectLinkApproval) CanPrune(now time.Time, retention time.Duration) bool {
	return a.Status != ProjectLinkApprovalPending && !a.ResolvedAt.IsZero() && !a.ResolvedAt.Add(retention).After(now)
}
