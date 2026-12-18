package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// AIProjectLinkApprovalToDTO 不暴露内部实例/设备字段，也不传递本机路径或租约。
func AIProjectLinkApprovalToDTO(a do.ProjectLinkApproval) dto.AIProjectLinkApprovalView {
	return dto.AIProjectLinkApprovalView{ApprovalID: a.ApprovalID, RequestID: a.RequestID, LinkID: a.LinkID, SwitchEpoch: a.SwitchEpoch, ToolName: a.ToolName, ToolSummary: a.ToolSummary, Status: a.Status, Decision: a.Decision, Reason: a.Reason, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, ResolvedAt: a.ResolvedAt}
}
