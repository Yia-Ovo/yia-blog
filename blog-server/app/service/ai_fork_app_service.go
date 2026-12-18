package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"time"
)

func (s *AIAppService) ConfigureForks(r repo.AIForkRepo) { s.forks = r }

type AIForkCommand struct {
	AdminID                uint64
	ID, ImportID, ModelKey string
}

func forkPlan(value *do.AIForkSnapshot) *dto.AIForkPlan {
	messages := convert.AIConversationToDTO(do.AIConversation{Messages: value.Messages}, true).Messages
	return &dto.AIForkPlan{ID: value.ID, SourceID: value.Source.ID, Title: value.Source.Title, ModelKey: value.ModelKey, Digest: value.Digest, SourceUpdatedAt: value.Source.UpdatedAt, CreatedAt: value.CreatedAt, TotalMessages: len(value.Source.Messages), Messages: messages}
}
func (s *AIAppService) PrepareFork(ctx context.Context, cmd AIForkCommand) (*dto.AIForkPlan, error) {
	access, err := s.access(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	if err = s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if s.forks == nil || s.imports == nil {
		return nil, common.ServerErr.WithMsg("历史快照尚未配置。")
	}
	active, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	if err := s.domain.ImportedConversationAccess(do.AIConversation{OriginImportID: cmd.ImportID}, access, active); err != nil {
		return nil, err
	}
	value, err := s.forks.Get(ctx, cmd.AdminID, cmd.ID)
	if err == nil {
		if err := s.domain.ValidateForkPlan(value, cmd.ImportID, cmd.ModelKey); err != nil {
			return nil, err
		}
		return forkPlan(value), nil
	}
	if !errors.Is(err, repo.ErrAIForkNotFound) {
		return nil, aiStorageError(err)
	}
	source, err := s.imports.Get(ctx, cmd.AdminID, cmd.ImportID)
	if err != nil {
		return nil, aiStorageError(err)
	}
	value, err = s.domain.PrepareFork(access, cmd.ID, cmd.ModelKey, source, time.Now(), s.modelOptions())
	if err != nil {
		return nil, err
	}
	if err = s.forks.Put(ctx, value); err != nil {
		existing, readErr := s.forks.Get(ctx, cmd.AdminID, cmd.ID)
		if readErr != nil || s.domain.ValidateForkPlan(existing, cmd.ImportID, cmd.ModelKey) != nil {
			return nil, aiStorageError(err)
		}
		value = existing
	}
	return forkPlan(value), nil
}
func (s *AIAppService) ForkSource(ctx context.Context, adminID uint64, id string, before int) (*dto.AIImportedThread, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if err = s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if s.forks == nil {
		return nil, common.ServerErr
	}
	value, err := s.forks.Get(ctx, adminID, id)
	if err != nil {
		return nil, aiStorageError(err)
	}
	active, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	if err := s.domain.ValidateForkBinding(access, value, value.Source.ID, active); err != nil {
		return nil, err
	}
	messages, next, err := s.domain.ImportedPage(&value.Source, access, before)
	if err != nil {
		return nil, err
	}
	return &dto.AIImportedThread{ID: id, Title: value.Source.Title, UpdatedAt: value.Source.UpdatedAt, TotalMessages: len(value.Source.Messages), NextBefore: next, Messages: convert.AIConversationToDTO(do.AIConversation{Messages: messages}, true).Messages}, nil
}
