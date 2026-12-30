package service

import (
	appresult "blog-server/app/result"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
)

// aiImportUseCases 只持有该用例所需的仓储、领域规则和明确回调，不持有整个 AIAppService。

type aiImportUseCases struct {
	access                    func(context.Context, uint64) (do.AIAccess, error)
	domain                    *domainservice.AIDomainService
	imports                   repo.AIImportRepo
	importedBridgeAttachments func(context.Context, *do.AIImportedThread, []do.AIMessage, []appresult.AIMessage) error
}

// importUseCases 使用本次调用的配置引用；IOC 分阶段装配与原共享锁/名额保持一致。
func (s *AIAppService) importUseCases() aiImportUseCases {
	return aiImportUseCases{access: s.access, domain: s.domain, imports: s.imports, importedBridgeAttachments: s.importedBridgeAttachments}
}
