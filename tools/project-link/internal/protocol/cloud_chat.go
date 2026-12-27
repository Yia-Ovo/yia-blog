package protocol

import "time"

// CloudChatOpenReq 选择项目的云端聊天；原项目绑定只作为身份来源，不派发本机任务。
type CloudChatOpenReq struct {
	OriginLinkID   string `json:"origin_link_id"`
	StudyID        string `json:"study_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	ModelKey       string `json:"model_key,omitempty"`
	ContextMode    string `json:"context_mode,omitempty"`
}

// CloudModelOption 是服务端已注册的模型，不把模型 ID 固定为某个 CLI 执行器。
type CloudModelOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// CloudMessage 保留两端可见原文与实际回答模型。
type CloudMessage struct {
	ID              string    `json:"id"`
	Role            string    `json:"role"`
	Content         string    `json:"content"`
	Status          string    `json:"status"`
	ModelKey        string    `json:"model_key,omitempty"`
	ClientRequestID string    `json:"client_request_id,omitempty"`
	CreateAt        time.Time `json:"create_at"`
}

// CloudConversation 是网页、手机与终端共用的逻辑聊天，底层模型会话不作为它的身份。
type CloudConversation struct {
	ID                  string         `json:"id"`
	Title               string         `json:"title"`
	ContextMode         string         `json:"context_mode"`
	StudyID             string         `json:"study_id,omitempty"`
	OriginLinkID        string         `json:"origin_link_id,omitempty"`
	OriginLinkProjectID string         `json:"origin_link_project_id,omitempty"`
	ModelKey            string         `json:"model_key,omitempty"`
	UpdateAt            time.Time      `json:"update_at"`
	Messages            []CloudMessage `json:"messages,omitempty"`
}

type CloudChatView struct {
	Conversation CloudConversation  `json:"conversation"`
	Models       []CloudModelOption `json:"models"`
}

type CloudChatModelReq struct {
	OriginLinkID   string `json:"origin_link_id"`
	ConversationID string `json:"conversation_id"`
	ModelKey       string `json:"model_key"`
}

// CloudChatSendReq 的请求标识在首次联网前固定，丢回执不产生新标识重新发送。
type CloudChatSendReq struct {
	OriginLinkID   string `json:"origin_link_id"`
	ConversationID string `json:"conversation_id"`
	RequestID      string `json:"request_id"`
	Content        string `json:"content"`
	StudyID        string `json:"study_id,omitempty"`
	ContextMode    string `json:"context_mode,omitempty"`
	ModelKey       string `json:"model_key,omitempty"`
}

type CloudStreamSnapshot struct {
	ConversationID string `json:"conversation_id"`
	RequestID      string `json:"request_id,omitempty"`
	ModelKey       string `json:"model_key,omitempty"`
	Content        string `json:"content,omitempty"`
	Status         string `json:"status,omitempty"`
	Active         bool   `json:"active"`
}

type CloudStreamEvent struct {
	Type           string    `json:"type"`
	ConversationID string    `json:"conversation_id"`
	RequestID      string    `json:"request_id"`
	ModelKey       string    `json:"model_key,omitempty"`
	Delta          string    `json:"delta,omitempty"`
	Message        string    `json:"message,omitempty"`
	TS             time.Time `json:"ts"`
}

// CloudStreamUpdate 是有界实时流的快照或增量，正文仍以最终保存的聊天原文核对。
type CloudStreamUpdate struct {
	Snapshot *CloudStreamSnapshot
	Event    *CloudStreamEvent
}
