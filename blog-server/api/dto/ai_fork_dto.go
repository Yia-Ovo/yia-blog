package dto

import "time"

type AIForkReq struct {
	ID       string `json:"id" binding:"required,min=16,max=64"`
	ImportID string `json:"import_id" binding:"required,min=16,max=64"`
	ModelKey string `json:"model_key" binding:"required,oneof=default gemini cc"`
}
type AIForkPlan struct {
	ID              string      `json:"id"`
	SourceID        string      `json:"source_id"`
	Title           string      `json:"title"`
	ModelKey        string      `json:"model_key"`
	Digest          string      `json:"digest"`
	SourceUpdatedAt time.Time   `json:"source_updated_at"`
	CreatedAt       time.Time   `json:"created_at"`
	TotalMessages   int         `json:"total_messages"`
	Messages        []AIMessage `json:"messages"`
}
