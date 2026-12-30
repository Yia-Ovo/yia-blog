package service

import (
	appresult "blog-server/app/result"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"time"
)

func (s *aiBridgeUseCases) publishBridgeAPIResult(ctx context.Context, id uint64, requestID string, conversation *do.AIConversation) error {
	a, _, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		return s.domain.ReconcileBridgeAPI(st, a, requestID, conversation, time.Now())
	})
}

func (s *aiBridgeUseCases) reconcileBridgeAPIResults(ctx context.Context, a do.AIAccess, st *do.AIBridgeState) error {
	if s.states == nil {
		return nil
	}
	needsReconcile := false
	for _, job := range st.Jobs {
		if job.Executor == consts.AIBridgeExecutorAPI && job.Status != consts.AIBridgeCompleted && job.Status != consts.AIBridgeCancelled {
			needsReconcile = true
			break
		}
	}
	if !needsReconcile {
		return nil
	}

	return s.update(ctx, a, func(state *do.AIState) error {
		s.domain.ExpirePending(state, time.Now())
		for _, job := range st.Jobs {
			if job.Executor != consts.AIBridgeExecutorAPI || job.Status == consts.AIBridgeCompleted || job.Status == consts.AIBridgeCancelled {
				continue
			}
			c, err := s.domain.Conversation(state, a.AdminID, bridgeAPIConversationID(job.ThreadID))
			if err != nil {
				continue
			}
			if err := s.domain.ReconcileBridgeAPI(st, a, job.ID, c, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *aiBridgeUseCases) BridgeOfflineHistory(ctx context.Context, token, threadID string) (*appresult.AIBridgeOfflineHistory, error) {
	id, v, err := bridgeCredentialID(token, 3)
	if err != nil {
		return nil, err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &appresult.AIBridgeOfflineHistory{Jobs: []appresult.AIBridgeJob{}}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, a, v[1], bridgeHash(token), version); err != nil {
			return err
		}
		if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
			return err
		}
		jobs, err := s.domain.BridgeAPIHistory(st, a, threadID)
		if err != nil {
			return err
		}
		for _, job := range jobs {
			result.Jobs = append(result.Jobs, appresult.AIBridgeJobFromDO(job))
		}
		return nil
	})
	return result, aiStorageError(err)
}
