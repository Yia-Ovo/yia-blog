package ioc

import (
	appSrv "blog-server/app/service"
	"blog-server/config"
	domainRepo "blog-server/domain/repo"
	infraRepo "blog-server/infra/repo"
)

// newAISolProvider 只使用主 Responses API 凭据，不从其他通道兜底借用配置。
func newAISolProvider(ai config.AIConfig) domainRepo.AIModelRepo {
	if ai.APIKey == "" || ai.BaseURL == "" {
		return nil
	}
	return infraRepo.NewAIResponsesRepo(ai.BaseURL, ai.APIKey, appSrv.AISolModelName)
}
