package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"unicode/utf8"
)

const studyPersistenceWarning = "本轮回答已保存，但云端训练接续记忆暂未保存，请稍后重试。"

// StudyPersistenceWarning 保留已完成回答，并让轮询端也能看到训练状态未持久化的结果。
func (s *AIDomainService) StudyPersistenceWarning(state *do.AIState, access do.AIAccess, conversationID, requestID string) error {
	if state == nil || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	c, err := s.Conversation(state, access.AdminID, conversationID)
	if err != nil {
		return err
	}
	if c.ContextMode != consts.AIContextProject || !isValidProjectLinkID(c.OriginLinkID) || !aiIDPattern.MatchString(requestID) {
		return common.ParamErr
	}
	warningID := requestID + "-study-warning"
	for _, m := range c.Messages {
		if m.ID == warningID {
			return nil
		}
	}
	for i := range c.Messages {
		m := &c.Messages[i]
		if m.RequestID != requestID || m.Role != consts.AIRoleAssistant || m.Status != consts.AIStatusCompleted {
			continue
		}
		suffix := "\n\n" + studyPersistenceWarning
		if strings.HasSuffix(m.Content, suffix) {
			return nil
		}
		if utf8.RuneCountInString(m.Content)+utf8.RuneCountInString(suffix) <= consts.AIAnswerMaxRunes {
			m.Content += suffix
			return nil
		}
		if len(c.Messages) >= consts.AIMaxMessages {
			return common.ParamErr.WithMsg("聊天已满，训练状态保存失败提示无法追加。")
		}
		c.Messages = append(c.Messages, do.AIMessage{ID: warningID, Role: consts.AIRoleAssistant, Content: studyPersistenceWarning, Status: consts.AIStatusCompleted, CreateAt: c.UpdateAt})
		return nil
	}
	return common.ParamErr.WithMsg("训练状态保存失败提示对应的已完成回答不存在。")
}
