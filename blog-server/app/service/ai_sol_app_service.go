package service

import "blog-server/domain/repo"

// AISolModelName 是云端 HTTP 通道型号，与电脑 app-server 配置完全独立。
const AISolModelName = "gpt-6.1-sol"

// ConfigureSol 仅由 IOC 注入主 Responses API 的独立 Sol 仓储。
func (s *AIAppService) ConfigureSol(provider repo.AIModelRepo, model string) {
	s.solProvider, s.solModel = provider, model
}
