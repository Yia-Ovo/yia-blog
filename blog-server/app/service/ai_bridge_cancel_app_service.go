package service

import (
	"blog-server/domain/do"
	"context"
	"time"
)

// AIBridgeCancelCommand 的身份由入口提供，不依赖HTTP请求模型。
type AIBridgeCancelCommand struct {
	AdminID  uint64
	ThreadID string
	JobIDs   []string
}

// CancelBridge 在同一个持久化更新中与电脑领取互斥，返回服务端确认的逐条结果。
func (s *AIAppService) CancelBridge(ctx context.Context, command AIBridgeCancelCommand) (*do.AIBridgeCancelResult, error) {
	access, _, err := s.bridgeOwner(ctx, command.AdminID)
	if err != nil {
		return nil, err
	}
	var view *do.AIBridgeCancelResult
	err = s.bridge.Update(ctx, access.AdminID, func(state *do.AIBridgeState) error {
		result, err := s.domain.CancelBridgeJobs(state, access, command.ThreadID, command.JobIDs, time.Now())
		if err != nil {
			return err
		}
		view = result
		return nil
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	return view, nil
}
