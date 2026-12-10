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
	if existing != nil && requestID != "" {
		for _, message := range existing.Messages {
			if message.RequestID != requestID || message.Role != consts.AIRoleUser {
				continue
			}
			bound := message.ModelKey
			if bound == "" {
				bound = current
			}
			if key != "" && key != bound {
				return nil, false, common.ParamErr.WithMsg("重复请求内容不一致。")
			}
			key = bound
			break
		}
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
	conversation, created, err := s.PrepareContextTurn(state, access, conversationID, requestID, content, now, mode, files)
	if err != nil {
		return nil, false, err
	}
	// 先固定旧单模型记录的网页请求，再更新后续默认；原生种子消息不猜模型。
	for i := range conversation.Messages {
		message := &conversation.Messages[i]
		if message.RequestID == "" {
			continue
		}
		if created && message.RequestID == requestID {
			message.ModelKey = key
		} else if message.ModelKey == "" {
			message.ModelKey = current
		}
	}
	if created {
		conversation.ModelKey = key
	}
	return conversation, created, nil
}
