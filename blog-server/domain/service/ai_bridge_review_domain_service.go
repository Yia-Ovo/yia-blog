package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
)

// ReviewBridgeJob 仅标记所有者已查看电脑端待核对记录，不改变任务或释放执行租约。
func (s *AIDomainService) ReviewBridgeJob(state *do.AIBridgeState, access do.AIAccess, id string, now time.Time) (*do.AIBridgeJob, error) {
	if state == nil {
		return nil, common.ParamErr
	}
	if err := s.AuthorizeBridge(state, access); err != nil {
		return nil, err
	}
	if !aiIDPattern.MatchString(id) || now.IsZero() {
		return nil, common.ParamErr
	}
	for i := range state.Jobs {
		job := &state.Jobs[i]
		if job.ID != id {
			continue
		}
		if (job.Executor != "" && job.Executor != consts.AIBridgeExecutorDesktop) ||
			(job.Status != consts.AIBridgeFailed && job.Status != consts.AIBridgeUncertain) {
			return nil, common.ParamErr.WithMsg("仅可确认电脑端失败或待核对记录。")
		}
		if job.ReviewedAt == nil {
			reviewedAt := now
			job.ReviewedAt = &reviewedAt
		}
		return job, nil
	}
	return nil, common.ParamErr.WithMsg("接续记录不存在。")
}
