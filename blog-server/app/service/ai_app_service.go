package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/logger"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"
)

type AISendCommand struct {
	studyLeaseKey                      string
	StudyID                            string
	OriginLinkID                       string
	generationControl                  *aiGenerationControl
	ForkSnapshotID, ForkNotes          string
	SharedRecordID                     string
	AdminID                            uint64
	ConversationID, RequestID, Content string
	ContextMode                        string
	ModelKey                           string
	ImportID                           string
	Attachments                        []do.AIAttachment
	WebSearch                          *bool
	bridgeJobID                        string // 仅由项目原聊天自动路由填写，不接受 HTTP DTO 提交。
}

// AIAppService 编排私有资料、持久化和模型调用；不授予模型读写文件或执行命令的工具。
type AIAppService struct {
	registeredModels    []aiRegisteredModel // 仅在IOC初始化注册，运行期只读且有界。
	modelHealth         *aiModelHealthCache
	modelHealthMu       sync.Mutex
	studyMu             sync.Mutex
	studyInFlight       map[string]struct{}
	studyMemory         repo.AIStudyMemoryRepo
	studyDomain         *domainservice.AIStudyMemoryDomainService
	solProvider         repo.AIModelRepo
	solModel            string
	projectLinks        repo.AIProjectLinkRepo
	projectLinkDomain   *domainservice.AIProjectLinkDomainService
	generationMu        sync.Mutex
	generations         map[string]*aiGenerationControl
	forks               repo.AIForkRepo
	domain              *domainservice.AIDomainService
	states              repo.AIStateRepo
	knowledge           repo.AIKnowledgeRepo
	webSearch           repo.AIWebSearchRepo
	webSearchMaxResults int
	streamHub           repo.AIStreamHub
	provider            repo.AIModelRepo
	shared              repo.AISharedRepo
	geminiProvider      repo.AIModelRepo
	geminiModel         string
	ccProvider          repo.AIModelRepo
	ccModel             string
	imports             repo.AIImportRepo
	bridge              repo.AIBridgeRepo
	bridgeFiles         repo.AIBridgeAttachmentRepo
	previewCache        *bridgePreviewCache
	workspace           repo.AIWorkspaceRepo
	workerEnabled       bool
	workerKey           string
	enabled             bool
	model               string
	defaultModelName    string
	dailyLimit          int
	worker              chan struct{}
}

func NewAIAppService(domain *domainservice.AIDomainService, states repo.AIStateRepo, knowledge repo.AIKnowledgeRepo, provider repo.AIModelRepo, enabled bool, model string, dailyLimit int, imports ...repo.AIImportRepo) *AIAppService {
	value := &AIAppService{domain: domain, states: states, knowledge: knowledge, provider: provider, enabled: enabled, model: model, defaultModelName: model, dailyLimit: dailyLimit, worker: make(chan struct{}, consts.AIWorkerConcurrency)}
	value.modelHealth = newAIModelHealthCache(domain, time.Now)
	if len(imports) > 0 {
		value.imports = imports[0]
	}
	return value
}

func (s *AIAppService) access(ctx context.Context, adminID uint64) (do.AIAccess, error) {
	if !s.enabled {
		return do.AIAccess{}, common.Errno{Code: 503, Msg: "AI 助手尚未配置，请先完成服务器设置。"}
	}
	return s.domain.Access(ctx, adminID)
}

// ConfigureGemini 只在IOC初始化时注入已启用的普通API通道。
func (s *AIAppService) ConfigureGemini(provider repo.AIModelRepo, model string) {
	s.geminiProvider, s.geminiModel = provider, model
}

// ConfigureCC 只在IOC初始化时注入已启用的CC格式API通道。
func (s *AIAppService) ConfigureCC(provider repo.AIModelRepo, model string) {
	s.ccProvider, s.ccModel = provider, model
}

// ConfigureDefaultModelName 标明单通道作为默认模型时的来源，不改变模型或旧绑定。
func (s *AIAppService) ConfigureDefaultModelName(name string) {
	s.defaultModelName = name
}

// ConfigureWebSearch 注入受控公开联网搜索仓储，所有云端通道及离线自动路由共享此能力。
func (s *AIAppService) ConfigureWebSearch(search repo.AIWebSearchRepo, maxResults int) {
	s.webSearch = search
	if maxResults < 1 || maxResults > 8 {
		maxResults = consts.AIWebSearchMaxResults
	}
	s.webSearchMaxResults = maxResults
}

func (s *AIAppService) modelOptions() []do.AIModelOption {
	options := []do.AIModelOption{{ID: consts.AIModelDefault, Name: s.defaultModelName, Model: s.model}}
	if s.solProvider != nil {
		options = append(options, do.AIModelOption{ID: consts.AIModelSol, Name: "Sol", Model: s.solModel})
	}
	if s.ccProvider != nil {
		options = append(options, do.AIModelOption{ID: consts.AIModelCC, Name: "CC", Model: s.ccModel})
	}
	if s.geminiProvider != nil {
		options = append(options, do.AIModelOption{ID: consts.AIModelGemini, Name: "Neon", Model: s.geminiModel})
	}
	for _, registered := range s.registeredModels {
		options = append(options, registered.option)
	}
	return options
}

func (s *AIAppService) update(ctx context.Context, access do.AIAccess, change func(*do.AIState) error) error {
	return s.states.Update(ctx, access.AdminID, func(state *do.AIState) error {
		if err := s.domain.AuthorizeState(state, access); err != nil {
			return err
		}
		return change(state)
	})
}

func aiStorageError(err error) error {
	if err == nil {
		return nil
	}
	if errno, ok := err.(common.Errno); ok {
		return errno
	}
	logger.Error("[APP] AI 私有数据操作失败", zap.Error(err))
	return common.ServerErr.WithMsg("AI 数据暂时无法读取或保存，请稍后再试。")
}

func (s *AIAppService) Overview(ctx context.Context, adminID uint64) (*appresult.AIOverview, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	activeImports, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	documents := 0
	if access.PrivateKnowledge {
		documents, err = s.knowledge.Info(ctx)
		if err != nil {
			return nil, aiStorageError(err)
		}
	}
	result := &appresult.AIOverview{Model: s.model, DailyLimit: s.dailyLimit, KnowledgeDocuments: documents, PrivateKnowledgeEnabled: access.PrivateKnowledge, WebSearchEnabled: s.webSearch != nil, Conversations: []appresult.AIConversation{}}
	result.ForkSnapshots = s.forks != nil
	for _, option := range s.modelOptions() {
		result.Models = append(result.Models, appresult.AIModelOption{ID: option.ID, Name: option.Name, Model: option.Model})
	}
	err = s.update(ctx, access, func(state *do.AIState) error {
		s.domain.ExpirePending(state, time.Now())
		result.Memory = state.GeneralMemory
		if access.PrivateKnowledge {
			result.ProjectMemory = state.Memory
		}
		if state.Day == time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02") {
			result.Used = state.Requests
		}
		for _, c := range state.Conversations {
			if !s.domain.ImportedConversationVisible(c, activeImports) {
				continue
			}
			result.Conversations = append(result.Conversations, appresult.AIConversationFromDO(c, false))
		}
		return nil
	})
	sort.Slice(result.Conversations, func(i, j int) bool { return result.Conversations[i].UpdateAt.After(result.Conversations[j].UpdateAt) })
	return result, aiStorageError(err)
}

func (s *AIAppService) Conversation(ctx context.Context, adminID uint64, id string) (*appresult.AIConversation, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	activeImports, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	var result appresult.AIConversation
	err = s.update(ctx, access, func(state *do.AIState) error {
		s.domain.ExpirePending(state, time.Now())
		c, err := s.domain.Conversation(state, adminID, id)
		if err != nil {
			return err
		}
		if err := s.domain.ImportedConversationAccess(*c, access, activeImports); err != nil {
			return err
		}
		result = appresult.AIConversationFromDO(*c, true)
		return nil
	})
	return &result, aiStorageError(err)
}

func (s *AIAppService) SetMemory(ctx context.Context, adminID uint64, memory string, requestedMode ...string) error {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return err
	}
	mode := ""
	if len(requestedMode) > 0 {
		mode = requestedMode[0]
	}
	return aiStorageError(s.update(ctx, access, func(state *do.AIState) error { return s.domain.SetContextMemory(state, access, mode, memory) }))
}

func (s *AIAppService) DeleteConversation(ctx context.Context, adminID uint64, id string) error {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return err
	}
	return aiStorageError(s.update(ctx, access, func(state *do.AIState) error {
		s.domain.ExpirePending(state, time.Now())
		return s.domain.DeleteConversation(state, adminID, id)
	}))
}

// Send 先保存任务再后台生成，普通 API 仍在三秒内返回，不延长全站超时。
func (s *AIAppService) Send(ctx context.Context, cmd AISendCommand) (*appresult.AIConversation, error) {
	access, err := s.access(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	cmd.ModelKey = s.domain.NormalizeChatModelKey(cmd.ModelKey)
	cmd.ContextMode, err = s.domain.ContextMode(access, cmd.ContextMode)
	if err != nil {
		return nil, err
	}
	if cmd.ContextMode == consts.AIContextProject && s.studyMemory != nil {
		boundStudy, boundLink, e := s.conversationStudyBinding(ctx, access, cmd.ConversationID)
		if e != nil {
			return nil, e
		}
		if cmd.StudyID == "" {
			cmd.StudyID = boundStudy
		}
		if cmd.OriginLinkID == "" {
			cmd.OriginLinkID = boundLink
		}
	}
	var continuation *do.AIProjectLinkContinuation
	if cmd.OriginLinkID != "" {
		if err := s.domain.ImportedContextMode(access, cmd.ContextMode); err != nil {
			return nil, err
		}
		continuation, err = s.projectLinkContinuation(ctx, access, cmd.ConversationID, cmd.OriginLinkID)
		if err != nil {
			return nil, err
		}
	}
	if domainservice.NewAIStudyMemoryDomainService().IsMemoryCommand(cmd.Content, len(cmd.Attachments) != 0) {
		conversation, err := s.sendStudyMemoryCommand(ctx, access, cmd, continuation)
		if err != nil {
			return nil, err
		}
		result := appresult.AIConversationFromDO(*conversation, true)
		return &result, nil
	}
	var studyContext, studyID, studyProjectID string
	if cmd.ContextMode == consts.AIContextProject && cmd.OriginLinkID != "" && cmd.StudyID != "" && s.studyMemory != nil {
		study, e := s.studySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
		if e != nil {
			return nil, e
		}
		studyContext = aiStudyContext(study)
		studyID = study.StudyID
		studyProjectID = study.ProjectID
	}
	if cmd.ModelKey == consts.AIModelSol && s.solProvider == nil {
		return nil, common.Errno{Code: 503, Msg: "Sol 云端通道尚未配置；请配置服务器主 Responses API。"}
	}
	activeImports, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	var sharedRecord *do.AISharedRecord
	if cmd.SharedRecordID != "" {
		if err := s.domain.ImportedContextMode(access, cmd.ContextMode); err != nil {
			return nil, err
		}
		if err := s.reconcileShared(ctx, access); err != nil {
			return nil, aiStorageError(err)
		}
		sharedRecord, err = s.sharedRecord(ctx, access)
		if err != nil {
			return nil, err
		}
	}
	var imported *do.AIImportedThread
	var fork *do.AIForkSnapshot
	if cmd.ForkSnapshotID != "" {
		if s.forks == nil || cmd.ImportID == "" || cmd.SharedRecordID != "" {
			return nil, common.ParamErr
		}
		fork, err = s.forks.Get(ctx, cmd.AdminID, cmd.ForkSnapshotID)
		if err != nil {
			return nil, aiStorageError(err)
		}
		if err := s.domain.ValidateForkBinding(access, fork, cmd.ImportID, activeImports); err != nil {
			return nil, err
		}
	}
	if cmd.ImportID != "" && fork == nil {
		if err := s.domain.ImportedContextMode(access, cmd.ContextMode); err != nil {
			return nil, err
		}
		if s.imports == nil {
			return nil, common.ServerErr.WithMsg("本地历史同步尚未配置。")
		}
		imported, err = s.imports.Get(ctx, cmd.AdminID, cmd.ImportID)
		if err != nil {
			return nil, aiStorageError(err)
		}
	}
	studyLease, err := s.acquireStudy(access.AdminID, studyID)
	if err != nil {
		return nil, err
	}
	studyOwned := true
	defer func() {
		if studyOwned {
			s.releaseStudy(studyLease)
		}
	}()
	select {
	case s.worker <- struct{}{}:
	default:
		return nil, common.Errno{Code: 429, Msg: "AI 正在回答，请稍候再发送。"}
	}
	started := false
	var conversation do.AIConversation
	var memory string
	err = s.update(ctx, access, func(state *do.AIState) error {
		if existing, err := s.domain.Conversation(state, access.AdminID, cmd.ConversationID); err == nil {
			if err := s.domain.ImportedConversationAccess(*existing, access, activeImports); err != nil {
				return err
			}
		}
		if err := s.domain.BindSharedConversation(state, access, cmd.ConversationID, cmd.SharedRecordID, sharedRecord); err != nil {
			return err
		}
		if fork != nil {
			if err := s.domain.SeedFork(state, access, cmd.ConversationID, cmd.ForkNotes, fork, cmd.ModelKey); err != nil {
				return err
			}
		} else if imported != nil {
			if err := s.domain.SeedImportedConversation(state, access, cmd.ConversationID, imported); err != nil {
				return err
			}
		}
		if continuation != nil {
			if err := s.domain.SeedProjectLinkConversation(state, access, cmd.ConversationID, continuation); err != nil {
				return err
			}
		}
		if studyID != "" {
			if err := s.domain.BindStudyConversation(state, access, cmd.ConversationID, studyID, studyProjectID); err != nil {
				return err
			}
		}
		c, created, err := s.domain.PrepareModelContextTurn(state, access, cmd.ConversationID, cmd.RequestID, cmd.Content, time.Now(), cmd.ContextMode, cmd.ModelKey, s.modelOptions(), cmd.Attachments)
		if err != nil {
			return err
		}
		conversation = *c
		conversation.Messages = append([]do.AIMessage(nil), c.Messages...)
		started = created
		memory = s.domain.ContextMemory(state, cmd.ContextMode)
		if cmd.ContextMode == consts.AIContextProject {
			if studyID != "" {
				memory = studyContext
			} else {
				learning := s.domain.LearningContext(state, access, cmd.ConversationID)
				memory += "\n" + c.OriginLinkContext + "\n" + learning
			}
		}
		if sharedRecord != nil {
			memory += sharedContext(sharedRecord)
		}
		return nil
	})
	if err != nil || !started {
		<-s.worker
		if err != nil {
			return nil, aiStorageError(err)
		}
		result := appresult.AIConversationFromDO(conversation, true)
		return &result, nil
	}
	cmd.generationControl = s.registerGeneration(cmd.AdminID, cmd.ConversationID, cmd.RequestID)
	cmd.studyLeaseKey, studyOwned = studyLease, false
	go s.generate(cmd, conversation, memory, cmd.ContextMode == consts.AIContextProject)
	result := appresult.AIConversationFromDO(conversation, true)
	return &result, nil
}
