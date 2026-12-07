package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
)

// PrepareModelContextTurn 绑定服务端白名单模型，避免重试或切换模型重用另一条任务。
func (s *AIDomainService) PrepareModelContextTurn(state *do.AIState, access do.AIAccess, conversationID, requestID, content string, now time.Time, mode, key string, options []do.AIModelOption, files []do.AIAttachment) (*do.AIConversation, bool, error) {
	if state.AdminID != access.AdminID {
		return nil, false, common.PermissionErr
	}
	existing, _ := s.Conversation(state, access.AdminID, conversationID)
	current := consts.AIModelDefault
	if existing != nil && existing.ModelKey != "" {
		current = existing.ModelKey
	}
	if key == "" {
		key = current
	}
	allowed := false
	for _, option := range options {
		if option.ID == key {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, false, common.ParamErr.WithMsg("该模型尚未配置或不可用。")
	}
	// 尚未生成过网页任务的导入或共享会话可在第一问绑定模型；旧网页记录仍归默认模型。
	seedOnly := existing != nil && (existing.OriginImportID != "" || existing.SharedRecordID != "") && existing.ModelKey == ""
	if seedOnly {
		for _, message := range existing.Messages {
			if message.RequestID != "" {
				seedOnly = false
				break
			}
		}
	}
	if existing != nil && current != key && !seedOnly {
		return nil, false, common.ParamErr.WithMsg("切换模型时请新建对话。")
	}
	conversation, created, err := s.PrepareContextTurn(state, access, conversationID, requestID, content, now, mode, files)
	if err != nil {
		return nil, false, err
	}
	conversation.ModelKey = key
	return conversation, created, nil
}
