package service

import (
	"blog-server/domain/do"
	"context"
	"errors"
	"time"
)

var errCloudSyncReadOnly = errors.New("ai cloud sync read-only completed")

// AICloudSyncCommand 封装电脑开机拉取云端 project 对话增量的请求参数，不耦合 HTTP DTO。
type AICloudSyncCommand struct {
	Cursor string
	After  time.Time
	Limit  int
}

// CloudSync 仅凭已配对设备 Bearer Token 只读拉取所有者在云端产生的 project 模式已完成问答增量，不写回任何服务端状态。
func (s *AIAppService) CloudSync(ctx context.Context, token string, cmd AICloudSyncCommand) (*do.AICloudSyncView, error) {
	id, v, err := bridgeCredentialID(token, 3)
	if err != nil {
		return nil, err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	authErr := s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, a, v[1], bridgeHash(token), version); err != nil {
			return err
		}
		return errCloudSyncReadOnly
	})
	if authErr != nil && !errors.Is(authErr, errCloudSyncReadOnly) {
		return nil, aiStorageError(authErr)
	}

	var result *do.AICloudSyncView
	readErr := s.states.Update(ctx, id, func(st *do.AIState) error {
		view, err := s.domain.BuildCloudSyncDelta(a, st, cmd.After, cmd.Limit, cmd.Cursor)
		if err != nil {
			return err
		}
		result = view
		return errCloudSyncReadOnly
	})
	if readErr != nil && !errors.Is(readErr, errCloudSyncReadOnly) {
		return nil, aiStorageError(readErr)
	}
	return result, nil
}
