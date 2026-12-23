package consts

import "time"

const (
	AIRequestTimeout          = 10 * time.Second
	AIModelFirstByteTimeout   = 40 * time.Second
	AIModelStreamIdleTimeout  = 35 * time.Second
	AIModelHTTPTimeout        = 180 * time.Second
	AIGenerationTimeout       = 195 * time.Second
	AILeaseDuration           = 4 * time.Minute
	AIWorkerConcurrency       = 2
	AIStateMaxBytes           = 16 << 20
	AIMessageMaxRunes         = 4000
	AIAttachmentMaxCount      = 3
	AIImageMaxBytes           = 512 << 10
	AIImageMaxDimension       = 2048
	AITextFileMaxBytes        = 64 << 10
	AITextFileMaxRunes        = 8000
	AIAttachmentTextMaxRunes  = 12000
	AIAttachmentStateMaxBytes = 8 << 20
	AISendMaxBytes            = 3 << 20
	AIModelMaxImages          = 4
	AIAnswerMaxRunes          = 12000
	AIMemoryMaxRunes          = 4000
	AIMaxConversations        = 30
	AIMaxMessages             = 200
	AIStatusPending           = "pending"
	AIStatusCompleted         = "completed"
	AIStatusFailed            = "failed"
	AIRoleUser                = "user"
	AIRoleAssistant           = "assistant"
	AIKeyEnv                      = "YIA_AI_API_KEY"
	AIGeminiKeyEnv                = "YIA_GEMINI_API_KEY"
	AICCKeyEnv                    = "YIA_CC_API_KEY"
	AIWebSearchKeyEnv             = "YIA_AI_SEARCH_API_KEY"
	AIWebSearchProviderDuckDuckGo = "duckduckgo"
	AIWebSearchProviderTavily     = "tavily"
	AIWebSearchProviderBrave      = "brave"
	AIWebSearchTimeout            = 8 * time.Second
	AIWebSearchMaxResults         = 5
	AIWebSearchMaxQueryRunes      = 200
	AIWebSearchMaxBodyBytes       = 512 << 10
	AIModelDefault            = "default"
	AIModelGemini             = "gemini"
	AIModelCC                 = "cc"
	AIProtocolGemini          = "gemini"
	AIProtocolChatCompletions = "chat_completions"
	AIChatMaxTokens           = 8192 // 包含模型思考和正文，截断不视为完成。
	AIContextGeneral          = "general"
	AIContextProject          = "project"
	AIWorkerKeyEnv            = "YIA_AI_WORKER_KEY"
	AIImportMaxBytes          = 8 << 20
	AIImportMaxMessages       = 20000
	AIImportMaxThreads        = 200
	AIJobQueued               = "queued"
	AIJobRunning              = "running"
	AIJobReview               = "review"
	AIJobPublishQueued        = "publish_queued"
	AIJobPublishing           = "publishing"
	AIJobCompleted            = "completed"
	AIJobFailed               = "failed"
	AIJobDailyLimit           = 2
	AIJobMaxRecords           = 30
	AIJobLeaseDuration        = 20 * time.Minute
)
