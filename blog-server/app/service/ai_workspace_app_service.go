package service

import (
	appresult "blog-server/app/result"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
)

// CreateCodeJobCommand 的账号来自鉴权，不能由浏览器指定执行身份。
type CreateCodeJobCommand struct {
	AdminID                 uint64
	ID, Prompt, ContextMode string
}

type CodeJobReportCommand struct {
	AdminID                                               uint64
	ID, Lease, Phase, Summary, Diff, Checks, BaseRevision string
	TestsPassed                                           bool
}

// ConfigureWorkspace 在 IOC 装配独立任务仓储；WorkerKey 不复用模型密钥或管理员令牌。
func (s *AIAppService) ConfigureWorkspace(storage repo.AIWorkspaceRepo, enabled bool, key string) {
	s.workspace, s.workerEnabled, s.workerKey = storage, enabled && len(key) >= 32, key
}

// workspaceAccess 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) workspaceAccess(ctx context.Context, id uint64) (do.AIAccess, error) {
	usecases := s.workspaceUseCases()
	return usecases.workspaceAccess(ctx, id)
}

// Workspace 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) Workspace(ctx context.Context, id uint64) (*appresult.AIWorkspace, error) {
	usecases := s.workspaceUseCases()
	return usecases.Workspace(ctx, id)
}

// CreateCodeJob 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) CreateCodeJob(ctx context.Context, cmd CreateCodeJobCommand) (*appresult.AICodeJob, error) {
	usecases := s.workspaceUseCases()
	return usecases.CreateCodeJob(ctx, cmd)
}

// PublishCodeJob 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) PublishCodeJob(ctx context.Context, id uint64, jobID string, digest string) error {
	usecases := s.workspaceUseCases()
	return usecases.PublishCodeJob(ctx, id, jobID, digest)
}

// workerAuthenticate 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) workerAuthenticate(key string) error {
	usecases := s.workspaceUseCases()
	return usecases.workerAuthenticate(key)
}

// ClaimCodeJob 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ClaimCodeJob(ctx context.Context, key string) (*appresult.AIWorkerJob, error) {
	usecases := s.workspaceUseCases()
	return usecases.ClaimCodeJob(ctx, key)
}

// ReportCodeJob 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ReportCodeJob(ctx context.Context, key string, cmd CodeJobReportCommand) error {
	usecases := s.workspaceUseCases()
	return usecases.ReportCodeJob(ctx, key, cmd)
}
