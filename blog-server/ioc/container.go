/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-12-04 02:09:58
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-12-30 07:30:58
 * @FilePath: \yia-blog\blog-server\ioc\container.go
 * @Description:
 *
 * Copyright (c) 2026 by Yia 1372594487@qq.com, All Rights Reserved.
 */
package ioc

import (
	appSrv "blog-server/app/service"
	"blog-server/assets"
	"blog-server/common/consts"
	"blog-server/config"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	domainSrv "blog-server/domain/service"
	infraRepo "blog-server/infra/repo"
	"path/filepath"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

var AppContainer *Container

// Container 真正的DI容器，所有依赖放在结构体里
type Container struct {
	NewsApp                 *appSrv.NewsAppService
	TrafficMonitor          domainRepo.TrafficMonitorRepo
	TrafficGuard            domainRepo.TrafficGuardRepo
	TrafficDomain           *domainSrv.TrafficDomainService
	TrafficApp              *appSrv.TrafficAppService
	AIApp                   *appSrv.AIAppService
	AIStreamHub             domainRepo.AIStreamHub
	AIProjectLinkRepo       domainRepo.AIProjectLinkRepo
	AIProjectLinkDomain     *domainSrv.AIProjectLinkDomainService
	AIProjectLinkApp        *appSrv.AIProjectLinkAppService
	AIProjectLinkRealtime   domainRepo.AIProjectLinkRealtimeHub
	WeatherApp              *appSrv.WeatherAppService
	QuoteApp                *appSrv.QuoteAppService
	ArticleImageRepo        domainRepo.ArticleImageRepo
	ArticleImageDomain      *domainSrv.ArticleImageDomainService
	ArticleImageApp         *appSrv.ArticleImageAppService
	AvatarRepo              domainRepo.AvatarRepo
	AvatarDomain            *domainSrv.AvatarDomainService
	AvatarApp               *appSrv.AvatarAppService
	AppearanceRepo          domainRepo.AppearanceRepo
	AppearanceDomain        *domainSrv.AppearanceDomainService
	AppearanceApp           *appSrv.AppearanceAppService
	CommentReviewRepo       domainRepo.CommentReviewRepo
	CommentModerationDomain *domainSrv.CommentModerationDomainService
	CommentModerationApp    *appSrv.CommentModerationAppService
	// 基础
	Config *config.GlobalConfig
	DB     *gorm.DB
	Redis  *redis.Client
	// ReadCacheRedis 由容器创建并交给入口关闭，使用独立短超时池隔离鉴权 Redis。
	ReadCacheRedis *redis.Client

	// Repo 仓储
	UserRepo      domainRepo.UserMysqlRepo
	UserRedis     domainRepo.UserRedisRepo
	AdminRepo     domainRepo.AdminMysqlRepo
	AdminRoleRepo domainRepo.AdminRoleRepo
	AdminRedis    domainRepo.AdminRedisRepo
	CategoryRepo  domainRepo.CategoryMysqlRepo
	CategoryRedis domainRepo.ReadCacheRepo
	ArticleRepo   domainRepo.ArticleMysqlRepo
	ArticleRedis  domainRepo.ReadCacheRepo
	CommentRepo   domainRepo.CommentMysqlRepo
	CommentRedis  domainRepo.CommentRedisRepo

	// Domain 领域服务
	CommentDomain *domainSrv.CommentDomainService
	// Admain 领域服务
	AdminDomain              *domainSrv.AdminDomainService
	AdminAuthorizationDomain *domainSrv.AdminAuthorizationDomainService
	// User 领域服务
	UserDomain           *domainSrv.UserDomainService
	UserManagementDomain *domainSrv.UserManagementDomainService
	// Category 领域服务
	CategoryDomain *domainSrv.CategoryDomainService
	// Article 领域服务
	ArticleDomain           *domainSrv.ArticleDomainService
	ArticleManagementDomain *domainSrv.ArticleManagementDomainService

	// App 应用服务
	UserApp              *appSrv.UserAppService
	UserManagementApp    *appSrv.UserManagementAppService
	AdminApp             *appSrv.AdminAppService
	CategoryApp          *appSrv.CategoryAppService
	ArticleApp           *appSrv.ArticleAppService
	CommentApp           *appSrv.CommentAppService
	ArticleManagementApp *appSrv.ArticleManagementAppService
}

// NewContainer 容器构造函数：自动依赖注入（DDD 标准）
func NewContainer(
	db *gorm.DB,
	rdb *redis.Client,
	conf *config.GlobalConfig,
) *Container {
	c := &Container{
		Config:         conf,
		DB:             db,
		Redis:          rdb,
		ReadCacheRedis: newReadCacheClient(rdb),
	}

	// ========== 初始化仓储 ==========
	c.UserRepo = infraRepo.NewUserMysqlRepo(db)
	c.UserRedis = infraRepo.NewUserRedisRepo(rdb, conf)

	c.AdminRepo = infraRepo.NewAdminMysqlRepo(db)
	c.AdminRoleRepo = infraRepo.NewAdminRoleMysqlRepo(db)
	c.AdminRedis = infraRepo.NewAdminRedisRepo(rdb, conf)

	c.CategoryRepo = infraRepo.NewCategoryMysqlRepo(db)
	c.CategoryRedis = infraRepo.NewReadCacheRedisRepo(c.ReadCacheRedis, consts.ReadCacheCategoryNamespace)

	c.ArticleRepo = infraRepo.NewArticleMysqlRepo(db)
	c.ArticleRedis = infraRepo.NewReadCacheRedisRepo(c.ReadCacheRedis, consts.ReadCacheArticleNamespace)

	commentRepo := infraRepo.NewCommentMysqlRepo(db)
	c.CommentRepo = commentRepo
	c.CommentReviewRepo = commentRepo
	c.CommentRedis = infraRepo.NewCommentRedisRepo(rdb, conf)

	// ========== 初始化领域服务 ==========
	c.CommentDomain = domainSrv.NewCommentDomainService(c.CommentRepo, c.ArticleRepo)
	c.AdminDomain = domainSrv.NewAdminDomainService(c.AdminRepo)
	c.AdminAuthorizationDomain = domainSrv.NewAdminAuthorizationDomainService(c.AdminRepo, c.AdminRoleRepo)
	c.AdminDomain.ConfigureRoleManagement(c.AdminAuthorizationDomain, c.AdminRoleRepo)
	c.UserDomain = domainSrv.NewUserDomainService(c.UserRepo)
	c.UserManagementDomain = domainSrv.NewUserManagementDomainService(c.UserRepo, c.AdminRepo)
	c.UserManagementDomain.ConfigureAuthorization(c.AdminAuthorizationDomain)
	c.AvatarRepo = infraRepo.NewAvatarFileRepo(conf.Storage.AvatarDir)
	c.AvatarDomain = domainSrv.NewAvatarDomainService(c.AdminDomain, c.UserDomain)
	c.AvatarApp = appSrv.NewAvatarAppService(c.AvatarDomain, c.AvatarRepo, c.AdminRedis, c.UserRedis)
	c.ArticleImageRepo = infraRepo.NewArticleImageFileRepo(conf.Storage.ArticleImageDir)
	c.ArticleImageDomain = domainSrv.NewArticleImageDomainService(c.AdminDomain, c.UserDomain)
	c.ArticleImageApp = appSrv.NewArticleImageAppService(c.ArticleImageDomain, c.ArticleImageRepo)
	c.CategoryDomain = domainSrv.NewCategoryDomainService(c.CategoryRepo, c.AdminDomain)
	c.ArticleDomain = domainSrv.NewArticleDomainService(c.ArticleRepo)
	c.ArticleManagementDomain = domainSrv.NewArticleManagementDomainService(c.ArticleDomain, c.UserDomain, c.AdminDomain)

	// ========== 初始化应用服务 ==========
	c.UserApp = appSrv.NewUserAppService(c.UserDomain, c.UserRedis)
	c.UserManagementApp = appSrv.NewUserManagementAppService(c.UserManagementDomain, c.UserRedis)
	c.AdminApp = appSrv.NewAdminAppService(c.AdminDomain, c.AdminRedis)
	c.CategoryApp = appSrv.NewCategoryAppService(c.CategoryDomain, c.CategoryRedis)
	c.ArticleApp = appSrv.NewArticleAppService(c.ArticleDomain, c.ArticleRedis, c.UserDomain, c.AdminDomain)
	c.CommentApp = appSrv.NewCommentAppService(c.CommentDomain, c.CommentRedis)
	c.ArticleManagementApp = appSrv.NewArticleManagementAppService(c.ArticleManagementDomain)

	c.CommentModerationDomain = domainSrv.NewCommentModerationDomainService(c.CommentDomain, c.AdminDomain, c.CommentReviewRepo)
	c.CommentModerationApp = appSrv.NewCommentModerationAppService(c.CommentModerationDomain, c.CommentRedis)
	c.AppearanceRepo = infraRepo.NewAppearanceFileRepo(assets.DailyArtwork)
	c.AppearanceDomain = domainSrv.NewAppearanceDomainService(c.AppearanceRepo)
	c.AppearanceApp = appSrv.NewAppearanceAppService(c.AppearanceDomain)
	c.WeatherApp = appSrv.NewWeatherAppService(domainSrv.NewWeatherDomainService(), infraRepo.NewWeatherHTTPRepo())
	quoteCfg := conf.Quote.Effective()
	c.QuoteApp = appSrv.NewQuoteAppService(
		domainSrv.NewQuoteDomainService(),
		infraRepo.NewQuoteHTTPRepo(quoteCfg.BaseURL, quoteCfg.InternalToken, quoteCfg.Timeout),
		quoteCfg.Enabled,
		quoteCfg.CacheTTL,
	)
	c.NewsApp = appSrv.NewNewsAppService(domainSrv.NewNewsDomainService(), infraRepo.NewNewsHTTPRepo(), infraRepo.NewNewsFileRepo(conf.Storage.NewsDir))
	c.TrafficMonitor = infraRepo.NewTrafficMemoryRepo(consts.TrafficDefaultMaxInFlight)
	c.TrafficGuard = infraRepo.NewTrafficGuardMemoryRepo(consts.TrafficDefaultMaxInFlight, consts.TrafficDefaultIPRatePerSec, consts.TrafficDefaultIPBurst)
	c.TrafficDomain = domainSrv.NewTrafficDomainService(c.AdminDomain)
	c.TrafficApp = appSrv.NewTrafficAppService(c.TrafficDomain, c.TrafficMonitor)
	ai := conf.AI.Effective()
	providers := newAIProviders(ai)
	aiDomain := domainSrv.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{AllowedAdminIDs: ai.AllowedAdminIDs, PrivateKnowledgeAdminIDs: ai.PrivateKnowledgeAdminIDs, AllowAllAdmins: ai.AllowAllAdmins}, ai.DailyLimit)
	c.AIApp = appSrv.NewAIAppService(
		aiDomain,
		infraRepo.NewAIStateFileRepo(ai.DataDir), infraRepo.NewAIKnowledgeFileRepo(ai.KnowledgeDir),
		providers.defaultProvider,
		ai.Enabled && providers.defaultProvider != nil && ai.DataDir != "" && ai.KnowledgeDir != "", providers.defaultModel, ai.DailyLimit,
		infraRepo.NewAIImportFileRepo(ai.ImportsDir),
	)
	c.AIApp.ConfigureDefaultModelName(providers.defaultName)
	if sol := newAISolProvider(ai); sol != nil {
		c.AIApp.ConfigureSol(sol, appSrv.AISolModelName)
	}
	if ai.DataDir != "" {
		c.AIApp.ConfigureStudyMemory(infraRepo.NewAIStudyMemoryFileRepo(filepath.Join(filepath.Dir(ai.DataDir), "study-memory")), domainSrv.NewAIStudyMemoryDomainService())
	}
	c.AIStreamHub = infraRepo.NewAIStreamHub()
	c.AIApp.ConfigureStreamHub(c.AIStreamHub)
	if ai.ImportsDir != "" {
		c.AIApp.ConfigureForks(infraRepo.NewAIForkFileRepo(filepath.Join(ai.ImportsDir, ".forks")))
	}
	c.AIApp.ConfigureWorkspace(infraRepo.NewAIWorkspaceFileRepo(ai.WorkspaceDir), ai.WorkerEnabled, ai.WorkerKey)
	c.AIApp.ConfigureShared(infraRepo.NewAISharedFileRepo(ai.SharedDir))
	if providers.geminiProvider != nil {
		c.AIApp.ConfigureGemini(providers.geminiProvider, providers.geminiModel)
	}
	if providers.ccProvider != nil {
		c.AIApp.ConfigureCC(providers.ccProvider, providers.ccModel)
	}
	configureRegisteredAIModels(c.AIApp, ai)
	if ai.Enabled && ai.WebSearch.IsEnabled() && (ai.WebSearch.Provider == consts.AIWebSearchProviderDuckDuckGo || ai.WebSearch.APIKey != "") {
		c.AIApp.ConfigureWebSearch(infraRepo.NewAIWebSearchHTTPRepo(ai.WebSearch.Provider, ai.WebSearch.APIKey), ai.WebSearch.MaxResults)
	}
	bridgeRepo := infraRepo.NewAIBridgeFileRepo(ai.BridgeDir)
	c.AIApp.ConfigureBridge(bridgeRepo)
	if ai.BridgeDir != "" {
		c.AIApp.ConfigureBridgeAttachments(infraRepo.NewAIBridgeAttachmentFileRepo(filepath.Join(ai.BridgeDir, "attachments")))
	}
	projectLinkDir := ""
	if ai.BridgeDir != "" {
		projectLinkDir = filepath.Join(filepath.Dir(ai.BridgeDir), "project-link")
	} else if ai.DataDir != "" {
		projectLinkDir = filepath.Join(filepath.Dir(ai.DataDir), "project-link")
	}
	c.AIProjectLinkRepo = infraRepo.NewAIProjectLinkFileRepo(projectLinkDir)
	c.AIProjectLinkDomain = domainSrv.NewAIProjectLinkDomainService(aiDomain)
	c.AIApp.ConfigureProjectLinks(c.AIProjectLinkRepo, c.AIProjectLinkDomain)
	c.AIProjectLinkApp = appSrv.NewAIProjectLinkAppService(c.AIProjectLinkDomain, aiDomain, c.AIProjectLinkRepo, bridgeRepo, ai.Enabled && projectLinkDir != "")
	c.AIProjectLinkRealtime = infraRepo.NewAIProjectLinkRealtimeHub()
	c.AIProjectLinkApp.ConfigureRealtimeHub(c.AIProjectLinkRealtime)
	return c
}

type aiProviders struct {
	defaultProvider domainRepo.AIModelRepo
	defaultModel    string
	defaultName     string
	geminiProvider  domainRepo.AIModelRepo
	geminiModel     string
	ccProvider      domainRepo.AIModelRepo
	ccModel         string
}

// newAIProviders 装配已启用的独立通道；只有一个通道时作为默认，避免重复选项。
func newAIProviders(ai config.AIConfig) aiProviders {
	providers := aiProviders{defaultModel: ai.Model, defaultName: ai.Model}
	if ai.APIKey != "" {
		providers.defaultProvider = infraRepo.NewAIResponsesRepo(ai.BaseURL, ai.APIKey, ai.Model)
	}
	var geminiProvider domainRepo.AIModelRepo
	if ai.Gemini.Enabled && ai.Gemini.APIKey != "" {
		switch ai.Gemini.Protocol {
		case consts.AIProtocolGemini:
			geminiProvider = infraRepo.NewAIGeminiRepo(ai.Gemini.BaseURL, ai.Gemini.APIKey, ai.Gemini.Model)
		case consts.AIProtocolChatCompletions:
			geminiProvider = infraRepo.NewAIChatCompletionsRepo(ai.Gemini.BaseURL, ai.Gemini.APIKey, ai.Gemini.Model)
		}
	}
	if geminiProvider != nil {
		if providers.defaultProvider == nil {
			providers.defaultProvider, providers.defaultModel, providers.defaultName = geminiProvider, ai.Gemini.Model, "Neon"
		} else {
			providers.geminiProvider, providers.geminiModel = geminiProvider, ai.Gemini.Model
		}
	}
	if ai.CC.Enabled && ai.CC.APIKey != "" {
		ccProvider := infraRepo.NewAIAnthropicRepo(ai.CC.BaseURL, ai.CC.APIKey, ai.CC.Model)
		if providers.defaultProvider == nil {
			providers.defaultProvider, providers.defaultModel, providers.defaultName = ccProvider, ai.CC.Model, "CC"
		} else {
			providers.ccProvider, providers.ccModel = ccProvider, ai.CC.Model
		}
	}
	return providers
}
