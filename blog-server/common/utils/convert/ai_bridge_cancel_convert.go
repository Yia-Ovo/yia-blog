package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// AIBridgeCancelToDTO 保留逐条状态与空数组，不伪造整批取消成功。
func AIBridgeCancelToDTO(result *do.AIBridgeCancelResult) dto.AIBridgeCancelView {
	view := dto.AIBridgeCancelView{Jobs: []dto.AIBridgeJob{}, CancelledIDs: []string{}, NotCancelled: []dto.AIBridgeCancelFailure{}}
	for _, job := range result.Jobs {
		view.Jobs = append(view.Jobs, AIBridgeJobToDTO(job))
	}
	view.CancelledIDs = append(view.CancelledIDs, result.CancelledIDs...)
	for _, failure := range result.NotCancelled {
		view.NotCancelled = append(view.NotCancelled, dto.AIBridgeCancelFailure{ID: failure.ID, Status: failure.Status, Reason: failure.Reason})
	}
	return view
}
