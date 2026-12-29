package ioc

import (
	appSrv "blog-server/app/service"
	"blog-server/common/utils/logger"
	"blog-server/config"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	infraRepo "blog-server/infra/repo"
	"go.uber.org/zap"
)

// configureRegisteredAIModels 只装配服务器声明的模型，配置失败不影响已有通道。
func configureRegisteredAIModels(app *appSrv.AIAppService, ai config.AIConfig) {
	if !ai.Enabled {
		return
	}
	for _, model := range ai.Models {
		if !model.Enabled {
			continue
		}
		if err := model.ValidateProvider(); err != nil {
			logger.Warn("[IOC] 跳过无效扩展模型配置", zap.Error(err))
			continue
		}
		var provider domainRepo.AIModelRepo
		switch model.Protocol {
		case "responses":
			provider = infraRepo.NewAIResponsesRepo(model.BaseURL, model.ResolvedAPIKey(), model.Model)
		case "chat_completions":
			provider = infraRepo.NewAIChatCompletionsRepo(model.BaseURL, model.ResolvedAPIKey(), model.Model)
		case "gemini":
			provider = infraRepo.NewAIGeminiRepo(model.BaseURL, model.ResolvedAPIKey(), model.Model)
		case "messages":
			provider = infraRepo.NewAIAnthropicRepo(model.BaseURL, model.ResolvedAPIKey(), model.Model)
		}
		if err := app.ConfigureRegisteredModel(do.AIModelOption{ID: model.ID, Name: model.Name, Model: model.Model}, provider); err != nil {
			logger.Warn("[IOC] 跳过无效扩展模型注册", zap.Error(err))
		}
	}
}
