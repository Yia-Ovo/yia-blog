package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
)

// aiWorkspaceUseCases 只持有该用例所需的仓储、领域规则和明确回调，不持有整个 AIAppService。

type aiWorkspaceUseCases struct {
	access        func(context.Context, uint64) (do.AIAccess, error)
	domain        *domainservice.AIDomainService
	enabled       bool
	knowledge     repo.AIKnowledgeRepo
	workerEnabled bool
	workerKey     string
	workspace     repo.AIWorkspaceRepo
}

// workspaceUseCases 使用本次调用的配置引用；IOC 分阶段装配与原共享锁/名额保持一致。
func (s *AIAppService) workspaceUseCases() aiWorkspaceUseCases {
	return aiWorkspaceUseCases{access: s.access, domain: s.domain, enabled: s.enabled, knowledge: s.knowledge, workerEnabled: s.workerEnabled, workerKey: s.workerKey, workspace: s.workspace}
}
