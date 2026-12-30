package service

import (
	appresult "blog-server/app/result"
	"blog-server/domain/do"
	"context"
)

// activeImportIDs 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) activeImportIDs(ctx context.Context, access do.AIAccess) (map[string]bool, error) {
	usecases := s.importUseCases()
	return usecases.activeImportIDs(ctx, access)
}

// ImportedThreads 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ImportedThreads(ctx context.Context, adminID uint64) ([]appresult.AIImportedThread, error) {
	usecases := s.importUseCases()
	return usecases.ImportedThreads(ctx, adminID)
}

// ImportedThread 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ImportedThread(ctx context.Context, adminID uint64, id string, before int) (*appresult.AIImportedThread, error) {
	usecases := s.importUseCases()
	return usecases.ImportedThread(ctx, adminID, id, before)
}

// SyncImportedThread 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) SyncImportedThread(ctx context.Context, value do.AIImportedThread) error {
	usecases := s.importUseCases()
	return usecases.SyncImportedThread(ctx, value)
}
