package model

import "time"

// AISharedRecordModel 私人运行文件不进入公开静态目录或 Git。
type AISharedRecordModel struct {
	Version     int                    `json:"version"`
	AdminID     uint64                 `json:"admin_id"`
	Revision    uint64                 `json:"revision"`
	Context     string                 `json:"context"`
	ContextHash string                 `json:"context_hash"`
	Messages    []AISharedMessageModel `json:"messages"`
}
type AISharedMessageModel struct {
	ID       string    `json:"id"`
	Source   string    `json:"source"`
	Role     string    `json:"role"`
	Content  string    `json:"content"`
	CreateAt time.Time `json:"create_at"`
}
