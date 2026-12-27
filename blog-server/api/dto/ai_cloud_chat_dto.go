package dto

// AICloudChatOpenReq 不接受账号、原生会话路径或模型凭据。
type AICloudChatOpenReq struct {
	OriginLinkID   string `json:"origin_link_id" binding:"required,min=16,max=64"`
	StudyID        string `json:"study_id" binding:"omitempty,max=96"`
	ConversationID string `json:"conversation_id" binding:"omitempty,min=16,max=64"`
	ModelKey       string `json:"model_key" binding:"omitempty,max=64"`
	ContextMode    string `json:"context_mode" binding:"omitempty,oneof=project"`
}

type AICloudChatModelReq struct {
	OriginLinkID   string `json:"origin_link_id" binding:"omitempty,min=16,max=64"`
	ConversationID string `json:"conversation_id" binding:"required,min=16,max=64"`
	ModelKey       string `json:"model_key" binding:"required,max=64"`
}

type AICloudChatConversationQuery struct {
	OriginLinkID string `form:"origin_link_id" binding:"required,min=16,max=64"`
	ID           string `form:"id" binding:"required,min=16,max=64"`
}

// AICloudChatView 是所有终端共同读取的云端聊天，不包含电脑执行状态。
type AICloudChatView struct {
	Conversation AIConversation  `json:"conversation"`
	Models       []AIModelOption `json:"models"`
}

// AICloudChatSendReq 限定设备纯聊天输入，显式拒绝尚未支持的附件与导入，避免静默丢失。
type AICloudChatSendReq struct {
	OriginLinkID   string         `json:"origin_link_id" binding:"required,min=16,max=64"`
	StudyID        string         `json:"study_id" binding:"omitempty,max=96"`
	ConversationID string         `json:"conversation_id" binding:"required,min=16,max=64"`
	RequestID      string         `json:"request_id" binding:"required,min=16,max=64"`
	Content        string         `json:"content" binding:"required,max=4000"`
	ModelKey       string         `json:"model_key" binding:"omitempty,max=64"`
	ContextMode    string         `json:"context_mode" binding:"omitempty,oneof=project"`
	Attachments    []AIAttachment `json:"attachments" binding:"max=0"`
	ImportID       string         `json:"import_id" binding:"max=0"`
	SharedRecordID string         `json:"shared_record_id" binding:"max=0"`
	ForkSnapshotID string         `json:"fork_snapshot_id" binding:"max=0"`
}
