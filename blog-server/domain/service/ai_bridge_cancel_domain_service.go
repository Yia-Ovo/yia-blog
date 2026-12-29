package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
)

// CancelBridgeJobs 只取消仍在排队的请求，不释放已领取/执行任务，也不改写原文和附件。
// 调用方必须在仓储的同一次原子更新内运行；领取与取消由该更新锁决定先后。
func (s *AIDomainService) CancelBridgeJobs(st *do.AIBridgeState, access do.AIAccess, threadID string, ids []string, now time.Time) (*do.AIBridgeCancelResult, error) {
	if st == nil {
		return nil, common.ParamErr
	}
	if err := s.AuthorizeBridge(st, access); err != nil {
		return nil, err
	}
	if !aiImportedIDPattern.MatchString(threadID) || now.IsZero() || len(ids) == 0 || len(ids) > consts.AIBridgeMaxPending {
		return nil, common.ParamErr
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !aiIDPattern.MatchString(id) || seen[id] {
			return nil, common.ParamErr
		}
		seen[id] = true
	}
	result := &do.AIBridgeCancelResult{Jobs: []do.AIBridgeJob{}, CancelledIDs: []string{}, NotCancelled: []do.AIBridgeCancelFailure{}}
	for _, id := range ids {
		var job *do.AIBridgeJob
		for i := range st.Jobs {
			if st.Jobs[i].ID == id && st.Jobs[i].ThreadID == threadID {
				job = &st.Jobs[i]
				break
			}
		}
		if job == nil {
			result.NotCancelled = append(result.NotCancelled, do.AIBridgeCancelFailure{ID: id, Status: "missing", Reason: "not_found"})
			continue
		}
		switch job.Status {
		case consts.AIBridgeQueued:
			job.Status = consts.AIBridgeCancelled
			job.UpdatedAt = now
			job.Lease, job.LeaseUntil = "", time.Time{}
			result.CancelledIDs = append(result.CancelledIDs, id)
		case consts.AIBridgeCancelled:
			// 丢失回执后重试仍成功，原取消时间及历史保持不变。
			result.CancelledIDs = append(result.CancelledIDs, id)
		default:
			reason := "not_queued"
			if job.Status == consts.AIBridgeClaimed || job.Status == consts.AIBridgeRunning {
				reason = job.Status
			}
			result.NotCancelled = append(result.NotCancelled, do.AIBridgeCancelFailure{ID: id, Status: job.Status, Reason: reason})
		}
		result.Jobs = append(result.Jobs, *job)
	}
	return result, nil
}
