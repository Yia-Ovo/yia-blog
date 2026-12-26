package dto

type AIMessageActionReq struct {
 ConversationID string `json:"conversation_id" binding:"required,max=64"`
 MessageID string `json:"message_id" binding:"required,max=128"`
 Action string `json:"action" binding:"required,oneof=stop withdraw"`
}
