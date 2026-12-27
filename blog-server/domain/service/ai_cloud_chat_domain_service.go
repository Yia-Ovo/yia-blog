package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

// ValidateDeviceCloudChatInput 保持设备云端入口为纯问答，不隐式执行导入或丢弃附件。
func (s *AIDomainService) ValidateDeviceCloudChatInput(files []do.AIAttachment, importID, sharedID, forkID string) error {
	if len(files) != 0 || importID != "" || sharedID != "" || forkID != "" {
		return common.ParamErr.WithMsg("设备云端聊天暂不支持附件或导入，请在网页聊天中发送。")
	}
	return nil
}

// NormalizeChatModelKey 将显示别名转换为服务端注册键，不接受模型端点或凭据。
func (s *AIDomainService) NormalizeChatModelKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "neon" {
		return consts.AIModelGemini
	}
	return key
}

// CloudChatConversation 校验云端聊天归属及真实项目来源，允许同项目设备接回旧 Link 的聊天。
func (s *AIDomainService) CloudChatConversation(state *do.AIState, access do.AIAccess, id, projectID string) (*do.AIConversation, error) {
	if state == nil || state.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	c, err := s.Conversation(state, access.AdminID, id)
	if err != nil {
		return nil, err
	}
	if projectID != "" {
		if err := s.PrivateWorkspace(access); err != nil {
			return nil, err
		}
		if c.ContextMode != consts.AIContextProject || c.OriginLinkProjectID != projectID || c.OriginLinkID == "" || c.OriginImportID != "" || c.ForkSnapshotID != "" || c.SharedRecordID != "" {
			return nil, common.PermissionErr.WithMsg("此聊天不属于已核验的项目云端会话。")
		}
	}
	return c, nil
}

// OpenCloudChat 在单次仓储事务内恢复同主题聊天或建立固定身份，避免双端同时创建分叉。
func (s *AIDomainService) OpenCloudChat(state *do.AIState, access do.AIAccess, id, studyID string, source *do.AIProjectLinkContinuation, now time.Time) (*do.AIConversation, error) {
	if state == nil || source == nil || state.AdminID != access.AdminID || source.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if source.ProjectID == "" || !isValidProjectLinkID(source.LinkID) {
		return nil, common.ParamErr
	}
	if studyID != "" {
		key, err := NewAIStudyMemoryDomainService().ResolveStudyKey(access, source.ProjectID, studyID)
		if err != nil || key != studyID {
			return nil, common.ParamErr.WithMsg("训练主题与项目来源不一致。")
		}
	}
	if id != "" {
		c, err := s.CloudChatConversation(state, access, id, source.ProjectID)
		if err != nil {
			return nil, err
		}
		if c.StudyID != studyID {
			return nil, common.ParamErr.WithMsg("聊天已属于另一主题，请重新选择。")
		}
		return c, nil
	}
	var latest *do.AIConversation
	for i := range state.Conversations {
		c := &state.Conversations[i]
		if c.ContextMode != consts.AIContextProject || c.StudyID != studyID || c.OriginLinkProjectID != source.ProjectID || c.OriginLinkID == "" || c.OriginImportID != "" || c.ForkSnapshotID != "" || c.SharedRecordID != "" {
			continue
		}
		if latest == nil || c.UpdateAt.After(latest.UpdateAt) || (c.UpdateAt.Equal(latest.UpdateAt) && c.ID < latest.ID) {
			latest = c
		}
	}
	if latest != nil {
		return latest, nil
	}
	hash := sha256.Sum256([]byte(source.ProjectID + "\x00" + studyID))
	id = fmt.Sprintf("cloud_%x", hash[:20])
	// 固定 ID 若被另一类型占用，领域校验拒绝覆盖。
	if err := s.SeedProjectLinkConversation(state, access, id, source); err != nil {
		return nil, err
	}
	if studyID != "" {
		if err := s.BindStudyConversation(state, access, id, studyID, source.ProjectID); err != nil {
			return nil, err
		}
	}
	c, err := s.CloudChatConversation(state, access, id, source.ProjectID)
	if err == nil {
		if c.StudyID != studyID {
			return nil, common.ParamErr.WithMsg("固定聊天身份已属于另一主题，请重新选择。")
		}
		c.UpdateAt = now.UTC()
	}
	return c, err
}

// SelectCloudChatModel 仅更改后续默认模型；在途请求保留原模型和原文。
func (s *AIDomainService) SelectCloudChatModel(state *do.AIState, access do.AIAccess, id, projectID, key string, options []do.AIModelOption, now time.Time) (*do.AIConversation, error) {
	c, err := s.CloudChatConversation(state, access, id, projectID)
	if err != nil {
		return nil, err
	}
	if c.ContextMode == consts.AIContextProject {
		if err := s.PrivateWorkspace(access); err != nil {
			return nil, err
		}
	}
	key = s.NormalizeChatModelKey(key)
	allowed := false
	for _, option := range options {
		if option.ID == key {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, common.Errno{Code: 503, Msg: "所选模型尚未配置，请选择可用通道。"}
	}
	if c.ModelKey == key {
		return c, nil
	}
	for _, m := range c.Messages {
		if m.Status == consts.AIStatusPending {
			return nil, common.Errno{Code: 429, Msg: "当前回复尚未结束，请完成后切换模型。"}
		}
	}
	c.ModelKey, c.UpdateAt = key, now.UTC()
	return c, nil
}
