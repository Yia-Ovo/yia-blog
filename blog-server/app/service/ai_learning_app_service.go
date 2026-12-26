package service

import (
	"blog-server/domain/do"
	"context"
	"errors"
	"time"
)

var errLearningReadOnly = errors.New("AI learning read-only completed")

func (s *AIAppService) ListLearning(ctx context.Context, adminID uint64, conversationID string) ([]do.AILearningRecord, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	result := []do.AILearningRecord{}
	err = s.update(ctx, access, func(state *do.AIState) error {
		records, e := s.domain.LearningRecords(state, access, conversationID)
		if e != nil {
			return e
		}
		result = records
		return errLearningReadOnly
	})
	if err != nil && !errors.Is(err, errLearningReadOnly) {
		return nil, aiStorageError(err)
	}
	return result, nil
}

func (s *AIAppService) SaveLearning(ctx context.Context, adminID uint64, record do.AILearningRecord) (*do.AILearningRecord, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	var saved *do.AILearningRecord
	err = s.update(ctx, access, func(state *do.AIState) error {
		var e error
		saved, e = s.domain.SaveLearningRecord(state, access, record, time.Now())
		return e
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	return saved, nil
}

func (s *AIAppService) DeleteLearning(ctx context.Context, adminID uint64, id string) error {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return err
	}
	return aiStorageError(s.update(ctx, access, func(state *do.AIState) error { return s.domain.DeleteLearningRecord(state, access, id) }))
}
