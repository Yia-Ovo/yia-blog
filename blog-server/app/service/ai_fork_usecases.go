package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
)

// aiForkUseCases 只持有该用例所需的仓储、领域规则和明确回调，不持有整个 AIAppService。

type aiForkUseCases struct {
	access          func(context.Context, uint64) (do.AIAccess, error)
	domain          *domainservice.AIDomainService
	imports         repo.AIImportRepo
	forks           repo.AIForkRepo
	activeImportIDs func(context.Context, do.AIAccess) (map[string]bool, error)
	modelOptions    func() []do.AIModelOption
}

// forkUseCases 使用本次调用的配置引用；IOC 分阶段装配与原共享锁/名额保持一致。
func (s *AIAppService) forkUseCases() aiForkUseCases {
	return aiForkUseCases{access: s.access, domain: s.domain, imports: s.imports, forks: s.forks, activeImportIDs: s.activeImportIDs, modelOptions: s.modelOptions}
}
