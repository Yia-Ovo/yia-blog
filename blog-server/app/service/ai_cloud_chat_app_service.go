package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"slices"
	"time"
)

// AICloudChatOpenCommand 选择逻辑聊天；未传模型时保留已选模型，首次训练默认 Sol。
type AICloudChatOpenCommand struct {
	OriginLinkID, StudyID, ConversationID, ModelKey string
}

type AICloudChatModelCommand struct {
	OriginLinkID, ConversationID, ModelKey string
}

// realCloudChatSource 每次设备操作核验真实项目关联，不依赖电脑在线或旧聊天快照授权。
func (s *AIAppService) realCloudChatSource(ctx context.Context, access do.AIAccess, linkID string) (*do.AIProjectLinkContinuation, error) {
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if s.projectLinks == nil || s.projectLinkDomain == nil {
		return nil, common.ServerErr.WithMsg("项目云端会话尚未配置。")
	}
	owner, _, err := s.projectLinkDomain.AuthorizeOwner(ctx, access.AdminID)
	if err != nil {
		return nil, err
	}
	var source *do.AIProjectLinkContinuation
	err = s.projectLinks.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		var e error
		source, e = s.projectLinkDomain.BuildProjectLinkContinuation(st, owner, linkID, time.Now())
		if e != nil {
			return e
		}
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return nil, aiStorageError(err)
	}
	return source, nil
}

func (s *AIAppService) openCloudChat(ctx context.Context, access do.AIAccess, cmd AICloudChatOpenCommand) (*do.AICloudChatView, error) {
	source, err := s.realCloudChatSource(ctx, access, cmd.OriginLinkID)
	if err != nil {
		return nil, err
	}
	studyID := ""
	if cmd.StudyID != "" {
		if s.studyMemory == nil || s.studyDomain == nil {
			return nil, common.ServerErr.WithMsg("训练原文记忆尚未配置。")
		}
		studyID, err = s.studyDomain.ResolveStudyKey(access, source.ProjectID, cmd.StudyID)
		if err != nil {
			return nil, err
		}
	}
	options := s.modelOptions()
	result := &do.AICloudChatView{Models: slices.Clone(options)}
	err = s.update(ctx, access, func(st *do.AIState) error {
		c, e := s.domain.OpenCloudChat(st, access, cmd.ConversationID, studyID, source, time.Now())
		if e != nil {
			return e
		}
		key := s.domain.NormalizeChatModelKey(cmd.ModelKey)
		if key == "" && c.ModelKey == "" {
			key = consts.AIModelDefault
			if studyID != "" {
				key = consts.AIModelSol
			}
		}
		if key != "" {
			c, e = s.domain.SelectCloudChatModel(st, access, c.ID, source.ProjectID, key, options, time.Now())
			if e != nil {
				return e
			}
		}
		result.Conversation = do.CloneAICloudChatConversation(*c)
		return nil
	})
	return result, aiStorageError(err)
}

func (s *AIAppService) OpenCloudChat(ctx context.Context, adminID uint64, cmd AICloudChatOpenCommand) (*do.AICloudChatView, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	return s.openCloudChat(ctx, access, cmd)
}

func (s *AIAppService) DeviceOpenCloudChat(ctx context.Context, token string, cmd AICloudChatOpenCommand) (*do.AICloudChatView, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.openCloudChat(ctx, access, cmd)
}

func (s *AIAppService) selectCloudChatModel(ctx context.Context, access do.AIAccess, cmd AICloudChatModelCommand, device bool) (*do.AIConversation, error) {
	projectID := ""
	if device || cmd.OriginLinkID != "" {
		source, err := s.realCloudChatSource(ctx, access, cmd.OriginLinkID)
		if err != nil {
			return nil, err
		}
		projectID = source.ProjectID
	}
	activeImports, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	var result do.AIConversation
	err = s.update(ctx, access, func(st *do.AIState) error {
		c, e := s.domain.CloudChatConversation(st, access, cmd.ConversationID, projectID)
		if e != nil {
			return e
		}
		if e := s.domain.ImportedConversationAccess(*c, access, activeImports); e != nil {
			return e
		}
		c, e = s.domain.SelectCloudChatModel(st, access, cmd.ConversationID, projectID, cmd.ModelKey, s.modelOptions(), time.Now())
		if e != nil {
			return e
		}
		result = do.CloneAICloudChatConversation(*c)
		return nil
	})
	return &result, aiStorageError(err)
}

func (s *AIAppService) SelectCloudChatModel(ctx context.Context, adminID uint64, cmd AICloudChatModelCommand) (*do.AIConversation, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	return s.selectCloudChatModel(ctx, access, cmd, false)
}

func (s *AIAppService) DeviceSelectCloudChatModel(ctx context.Context, token string, cmd AICloudChatModelCommand) (*do.AIConversation, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.selectCloudChatModel(ctx, access, cmd, true)
}

func (s *AIAppService) deviceCloudChatConversation(ctx context.Context, access do.AIAccess, linkID, id string) (*do.AIConversation, error) {
	source, err := s.realCloudChatSource(ctx, access, linkID)
	if err != nil {
		return nil, err
	}
	var result do.AIConversation
	err = s.update(ctx, access, func(st *do.AIState) error {
		c, e := s.domain.CloudChatConversation(st, access, id, source.ProjectID)
		if e != nil {
			return e
		}
		result = do.CloneAICloudChatConversation(*c)
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return nil, aiStorageError(err)
	}
	return &result, nil
}

func (s *AIAppService) DeviceCloudChatConversation(ctx context.Context, token, linkID, id string) (*do.AIConversation, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.deviceCloudChatConversation(ctx, access, linkID, id)
}

// DeviceSendCloudChat 使用与网页相同的无本机工具生成用例；不领取、核对或重放电脑队列。
func (s *AIAppService) DeviceSendCloudChat(ctx context.Context, token string, cmd AISendCommand) (*do.AIConversation, error) {
	requestLinkID := cmd.OriginLinkID
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := s.domain.ValidateDeviceCloudChatInput(cmd.Attachments, cmd.ImportID, cmd.SharedRecordID, cmd.ForkSnapshotID); err != nil {
		return nil, err
	}
	c, err := s.deviceCloudChatConversation(ctx, access, cmd.OriginLinkID, cmd.ConversationID)
	if err != nil {
		return nil, err
	}
	if cmd.StudyID != "" && s.studyDomain != nil {
		key, e := s.studyDomain.ResolveStudyKey(access, c.OriginLinkProjectID, cmd.StudyID)
		if e != nil || key != c.StudyID {
			return nil, common.ParamErr.WithMsg("请求训练主题与云端聊天不一致。")
		}
	}
	cmd.AdminID, cmd.ContextMode, cmd.StudyID, cmd.OriginLinkID = access.AdminID, c.ContextMode, c.StudyID, c.OriginLinkID
	cmd.ModelKey = s.domain.NormalizeChatModelKey(cmd.ModelKey)
	if _, err := s.Send(ctx, cmd); err != nil {
		return nil, err
	}
	// 复用旧接受用例，但新应用边界返回领域快照；只读核对不再次提交或生成。
	return s.deviceCloudChatConversation(ctx, access, requestLinkID, cmd.ConversationID)
}

// CheckDeviceCloudChatStreamAccess 在长连接期间复核配对、现行账号与真实项目归属。
func (s *AIAppService) CheckDeviceCloudChatStreamAccess(ctx context.Context, token, linkID, id string) error {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return err
	}
	if _, err := s.deviceCloudChatConversation(ctx, access, linkID, id); err != nil {
		return err
	}
	return s.CheckConversationStreamAccess(ctx, access.AdminID, id)
}

// SubscribeDeviceCloudChatStream 将设备终端接入与网页相同的有界实时总线。
func (s *AIAppService) SubscribeDeviceCloudChatStream(ctx context.Context, token, linkID, id string) (repo.AIStreamSubscription, do.AIStreamSnapshot, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, do.AIStreamSnapshot{}, err
	}
	if _, err := s.deviceCloudChatConversation(ctx, access, linkID, id); err != nil {
		return nil, do.AIStreamSnapshot{}, err
	}
	return s.SubscribeConversationStream(ctx, access.AdminID, id)
}
