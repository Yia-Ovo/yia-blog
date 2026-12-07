package dto

import "time"

type AISharedMessage struct {
	ID       string    `json:"id" binding:"required,min=16,max=128"`
	Source   string    `json:"source" binding:"required,oneof=codex claude"`
	Role     string    `json:"role" binding:"required,oneof=user assistant"`
	Content  string    `json:"content" binding:"required,max=100000"`
	CreateAt time.Time `json:"create_at" binding:"required"`
}

// AISharedSyncReq 没有账号或磁盘路径字段；空批次只读取共享历史。
type AISharedSyncReq struct {
	Messages          []AISharedMessage `json:"messages" binding:"max=200,dive"`
	Context           string            `json:"context" binding:"max=100000"`
	BaseContextHash   string            `json:"base_context_hash" binding:"max=64"`
	After             uint64            `json:"after"`
	WebConversationID string            `json:"web_conversation_id" binding:"max=64"`
}
type AISharedView struct {
	Revision    uint64            `json:"revision"`
	Context     string            `json:"context"`
	ContextHash string            `json:"context_hash"`
	Messages    []AISharedMessage `json:"messages"`
	NextAfter   uint64            `json:"next_after"`
	NextBefore  uint64            `json:"next_before"`
	Total       int               `json:"total"`
}
