package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"time"
)

// aiBridgeUseCases 只持有该用例所需的仓储、领域规则和明确回调，不持有整个 AIAppService。

type aiBridgeUseCases struct {
	domain                 *domainservice.AIDomainService
	bridge                 repo.AIBridgeRepo
	bridgeFiles            repo.AIBridgeAttachmentRepo
	enabled                bool
	imports                repo.AIImportRepo
	states                 repo.AIStateRepo
	provider               repo.AIModelRepo
	worker                 chan struct{}
	activeImportIDs        func(context.Context, do.AIAccess) (map[string]bool, error)
	pruneBridgeAttachments func(context.Context, *do.AIBridgeState, do.AIAccess, time.Time) error
	update                 func(context.Context, do.AIAccess, func(*do.AIState) error) error
	generate               func(AISendCommand, do.AIConversation, string, bool)
}

// bridgeUseCases 使用本次调用的配置引用；IOC 分阶段装配与原共享锁/名额保持一致。
func (s *AIAppService) bridgeUseCases() aiBridgeUseCases {
	return aiBridgeUseCases{domain: s.domain, bridge: s.bridge, bridgeFiles: s.bridgeFiles, enabled: s.enabled, imports: s.imports, states: s.states, provider: s.provider, worker: s.worker, activeImportIDs: s.activeImportIDs, pruneBridgeAttachments: s.pruneBridgeAttachments, update: s.update, generate: s.generate}
}
