package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// AICloudChatToDTO 沿用既有聊天和模型表示，不把私有接续正文放入 HTTP 响应。
func AICloudChatToDTO(value *do.AICloudChatView) *dto.AICloudChatView {
	if value == nil {
		return nil
	}
	result := &dto.AICloudChatView{Conversation: AIConversationToDTO(value.Conversation, true), Models: []dto.AIModelOption{}}
	for _, option := range value.Models {
		result.Models = append(result.Models, dto.AIModelOption{ID: option.ID, Name: option.Name, Model: option.Model})
	}
	return result
}

// AICloudChatConversationToDTO 统一设备会话响应与旧网页会话的消息、请求和来源字段。
func AICloudChatConversationToDTO(value *do.AIConversation) *dto.AIConversation {
	if value == nil {
		return nil
	}
	result := AIConversationToDTO(*value, true)
	return &result
}
