package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"time"
)

// SavedStudySource 在原 Link 清理后只认可已有、固定来源的私人项目对话。
func (s *AIDomainService) SavedStudySource(state *do.AIState, access do.AIAccess, linkID string) (bool, error) {
	if state == nil || state.AdminID != access.AdminID {
		return false, common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return false, err
	}
	if !isValidProjectLinkID(linkID) {
		return false, common.ParamErr
	}
	if err := s.AuthorizeState(state, access); err != nil {
		return false, err
	}
	for _, c := range state.Conversations {
		if c.OriginLinkID == linkID && c.ContextMode == consts.AIContextProject && c.OriginImportID == "" && c.ForkSnapshotID == "" && c.SharedRecordID == "" {
			return true, nil
		}
	}
	return false, nil
}

// PrepareStudyMemoryCommand 为确定性的保存口令创建回执，不扣模型请求额度或调用模型。
func (s *AIDomainService) PrepareStudyMemoryCommand(state *do.AIState, access do.AIAccess, conversationID, requestID, content string, now time.Time) (*do.AIConversation, bool, error) {
	if state == nil || state.AdminID != access.AdminID {
		return nil, false, common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return nil, false, err
	}
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, false, err
	}
	content = strings.TrimSpace(content)
	if !NewAIStudyMemoryDomainService().IsMemoryCommand(content, false) || !aiIDPattern.MatchString(conversationID) || !aiIDPattern.MatchString(requestID) || now.IsZero() {
		return nil, false, common.ParamErr
	}
	c, err := s.Conversation(state, access.AdminID, conversationID)
	if err != nil {
		return nil, false, err
	}
	if c.ContextMode != consts.AIContextProject || !isValidProjectLinkID(c.OriginLinkID) || c.OriginImportID != "" || c.ForkSnapshotID != "" || c.SharedRecordID != "" {
		return nil, false, common.ParamErr.WithMsg("请在已关联训练来源的私人项目对话中保存。")
	}
	s.ExpirePending(state, now)
	for i := range state.Conversations {
		for _, m := range state.Conversations[i].Messages {
			if m.RequestID == requestID && m.Role == consts.AIRoleUser {
				if state.Conversations[i].ID != conversationID || m.Content != content || len(m.Attachments) != 0 {
					return nil, false, studyConflict("重复保存口令的来源或内容不同。")
				}
				return c, false, nil
			}
			if state.Conversations[i].ID == conversationID && m.Status == consts.AIStatusPending {
				return nil, false, common.Errno{Code: 429, Msg: "已有问题正在回答，请稍候。"}
			}
		}
	}
	if len(c.Messages)+2 > consts.AIMaxMessages {
		return nil, false, common.ParamErr.WithMsg("此对话已达上限，请新建对话。")
	}
	c.Messages = append(c.Messages,
		do.AIMessage{ID: requestID + "-u", RequestID: requestID, Role: consts.AIRoleUser, Content: content, Status: consts.AIStatusCompleted, CreateAt: now},
		do.AIMessage{ID: requestID + "-a", RequestID: requestID, Role: consts.AIRoleAssistant, Status: consts.AIStatusPending, CreateAt: now})
	c.UpdateAt = now
	return c, true, nil
}
