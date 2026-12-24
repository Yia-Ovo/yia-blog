package do

import "time"

const (
	AIStreamEventDelta  = "delta"
	AIStreamEventStatus = "status"
	AIStreamEventDone   = "done"
	AIStreamEventError  = "error"
)

// AIStreamEvent 表示网页 AI 生成期间向已鉴权订阅者推送的单帧实时增量事件。
// 不包含凭据、本机路径或上游原始错误正文。
type AIStreamEvent struct {
	Type           string    `json:"type"`
	ConversationID string    `json:"conversation_id"`
	RequestID      string    `json:"request_id"`
	ModelKey       string    `json:"model_key,omitempty"`
	Delta          string    `json:"delta,omitempty"`
	Message        string    `json:"message,omitempty"`
	TS             time.Time `json:"ts"`
}

// AIStreamSnapshot 在新订阅建立时返回当前会话在途已生成正文，支持手机切后台重连无缝续播。
type AIStreamSnapshot struct {
	ConversationID string `json:"conversation_id"`
	RequestID      string `json:"request_id,omitempty"`
	ModelKey       string `json:"model_key,omitempty"`
	Content        string `json:"content,omitempty"`
	Status         string `json:"status,omitempty"`
	Active         bool   `json:"active"`
}
