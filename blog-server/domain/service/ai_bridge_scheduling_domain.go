package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
)

// ClaimBridgeConcurrent 恢复原任务；新任务仅跨聊天并行，同聊天不越过前序任务。
func (s *AIDomainService) ClaimBridgeConcurrent(st *do.AIBridgeState, a do.AIAccess, lease string, now time.Time, supports bool, held []do.AIBridgeHeldJob, skip []string) (*do.AIBridgeJob, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	if len(held) > 2 || len(skip) > 20 {
		return nil, common.ParamErr
	}
	known := map[string]bool{}
	for _, item := range held {
		if known[item.ID] || item.Lease == "" {
			return nil, common.ParamErr
		}
		found := false
		for _, job := range st.Jobs {
			if job.ID == item.ID && job.Executor != consts.AIBridgeExecutorAPI && bridgeEqual(job.Lease, item.Lease) && job.LeaseUntil.After(now) && (job.Status == consts.AIBridgeClaimed || job.Status == consts.AIBridgeRunning) {
				found = true
				break
			}
		}
		if !found {
			return nil, common.PermissionErr
		}
		known[item.ID] = true
	}
	blocked := map[string]bool{}
	deferred := map[string]bool{}
	for _, id := range skip {
		if st.Threads[id] != "yia-blog" && st.Threads[id] != "yia-project" {
			return nil, common.ParamErr
		}
		blocked[id] = true
		deferred[id] = true
	}
	st.Device.SupportsAttachments = supports
	s.ExpireBridge(st, now)
	active := 0
	for i := range st.Jobs {
		job := &st.Jobs[i]
		if job.Status == consts.AIBridgeUncertain && job.ReviewedAt == nil {
			blocked[job.ThreadID] = true
		}
		if job.Executor == consts.AIBridgeExecutorAPI {
			if job.Status == consts.AIBridgeRunning {
				blocked[job.ThreadID] = true
			}
			continue
		}
		if job.Status == consts.AIBridgeClaimed || job.Status == consts.AIBridgeRunning {
			active++
			blocked[job.ThreadID] = true
			// 暂缓只影响本轮恢复，原租约和设备并发占用保持。
			if !known[job.ID] && !deferred[job.ThreadID] {
				if len(job.Attachments) > 0 && !supports {
					continue
				}
				return job, nil
			}
		}
	}
	if active >= 2 {
		return nil, nil
	}
	for i := range st.Jobs {
		job := &st.Jobs[i]
		if job.Status != consts.AIBridgeQueued || blocked[job.ThreadID] {
			continue
		}
		blocked[job.ThreadID] = true
		// 按入队顺序阻挡后续任务，排在后面的API任务不能阻挡前面的电脑任务。
		if job.Executor == consts.AIBridgeExecutorAPI || (len(job.Attachments) > 0 && !supports) {
			continue
		}
		job.Status = consts.AIBridgeClaimed
		job.Lease = lease
		job.LeaseUntil = now.Add(consts.AIBridgeClaimDuration)
		job.UpdatedAt = now
		return job, nil
	}
	return nil, nil
}
