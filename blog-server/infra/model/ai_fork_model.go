package model

import "time"

type AIForkSnapshotModel struct {
	Version   int                   `json:"version"`
	AdminID   uint64                `json:"admin_id"`
	ID        string                `json:"id"`
	ModelKey  string                `json:"model_key"`
	Digest    string                `json:"digest"`
	CreatedAt time.Time             `json:"created_at"`
	Source    AIImportedThreadModel `json:"source"`
	Messages  []AIMessageModel      `json:"messages"`
}
