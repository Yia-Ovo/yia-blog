package service

import (
	"blog-server/api/dto"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"context"
	"time"
)

// AIBridgeReviewCommand 的身份来自管理员鉴权，不接收网页提交的状态或确认时间。
type AIBridgeReviewCommand struct {
	AdminID uint64
	JobID   string
}

// ReviewBridge 以当前超管身份编排确认元数据，不领取、重排或执行原任务。
func (s *AIAppService) ReviewBridge(ctx context.Context, command AIBridgeReviewCommand) (*dto.AIBridgeJob, error) {
	access, _, err := s.bridgeOwner(ctx, command.AdminID)
	if err != nil {
		return nil, err
	}
	var result dto.AIBridgeJob
	err = s.bridge.Update(ctx, access.AdminID, func(state *do.AIBridgeState) error {
		job, err := s.domain.ReviewBridgeJob(state, access, command.JobID, time.Now())
		if err != nil {
			return err
		}
		result = convert.AIBridgeJobToDTO(*job)
		return nil
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	return &result, nil
}
