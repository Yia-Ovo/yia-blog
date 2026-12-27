package do

import "slices"

// AICloudChatView 是项目逻辑聊天及可选模型，HTTP 表示由外层显式转换。
type AICloudChatView struct {
	Conversation AIConversation
	Models       []AIModelOption
}

// CloneAICloudChatConversation 固定读取快照，调用者修改消息、资料或附件不会影响仓储状态。
func CloneAICloudChatConversation(value AIConversation) AIConversation {
	result := value
	result.Messages = slices.Clone(value.Messages)
	for i := range result.Messages {
		result.Messages[i].Sources = slices.Clone(value.Messages[i].Sources)
		result.Messages[i].Attachments = slices.Clone(value.Messages[i].Attachments)
	}
	return result
}
