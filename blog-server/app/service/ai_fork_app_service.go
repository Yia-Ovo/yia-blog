package service

import (
	appresult "blog-server/app/result"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
)

type AIForkCommand struct {
	AdminID                uint64
	ID, ImportID, ModelKey string
}

func (s *AIAppService) ConfigureForks(r repo.AIForkRepo) { s.forks = r }

func forkPlan(value *do.AIForkSnapshot) *appresult.AIForkPlan {
	messages := appresult.AIConversationFromDO(do.AIConversation{Messages: value.Messages}, true).Messages
	return &appresult.AIForkPlan{ID: value.ID, SourceID: value.Source.ID, Title: value.Source.Title, ModelKey: value.ModelKey, Digest: value.Digest, SourceUpdatedAt: value.Source.UpdatedAt, CreatedAt: value.CreatedAt, TotalMessages: len(value.Source.Messages), Messages: messages}
}

// PrepareFork 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) PrepareFork(ctx context.Context, cmd AIForkCommand) (*appresult.AIForkPlan, error) {
	usecases := s.forkUseCases()
	return usecases.PrepareFork(ctx, cmd)
}

// ForkSource 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ForkSource(ctx context.Context, adminID uint64, id string, before int) (*appresult.AIImportedThread, error) {
	usecases := s.forkUseCases()
	return usecases.ForkSource(ctx, adminID, id, before)
}
