package model

import "time"

type AIBridgeModel struct {
	Version     int                       `json:"version"`
	AdminID     uint64                    `json:"admin_id"`
	PairHash    string                    `json:"pair_hash"`
	PairVersion uint64                    `json:"pair_version"`
	PairUntil   time.Time                 `json:"pair_until"`
	Device      AIBridgeDeviceModel       `json:"device"`
	Threads     map[string]string         `json:"threads"`
	Day         string                    `json:"day"`
	Requests    int                       `json:"requests"`
	Jobs        []AIBridgeJobModel        `json:"jobs"`
	Attachments []AIBridgeAttachmentModel `json:"attachments,omitempty"`
}

type AIBridgeDeviceModel struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	TokenHash           string    `json:"token_hash"`
	TokenVersion        uint64    `json:"token_version"`
	CreatedAt           time.Time `json:"created_at"`
	LastSeen            time.Time `json:"last_seen"`
	SupportsAttachments bool      `json:"supports_attachments,omitempty"`
}

type AIBridgeJobModel struct {
	ID          string                    `json:"id"`
	ThreadID    string                    `json:"thread_id"`
	Content     string                    `json:"content"`
	Status      string                    `json:"status"`
	Lease       string                    `json:"lease"`
	TurnID      string                    `json:"turn_id"`
	Message     string                    `json:"message"`
	Executor    string                    `json:"executor,omitempty"` // 空值兼容此前仅电脑接续的记录。
	Answer      string                    `json:"answer,omitempty"`   // API 答复属于队列记录，导入同步不能修改。
	CreatedAt   time.Time                 `json:"created_at"`
	UpdatedAt   time.Time                 `json:"updated_at"`
	ReviewedAt  *time.Time                `json:"reviewed_at,omitempty"`
	LeaseUntil  time.Time                 `json:"lease_until"`
	Attachments []AIBridgeAttachmentModel `json:"attachments,omitempty"`
}

// AIBridgeAttachmentModel 仅保存原文件摘要及绑定关系，正文位于独立私有目录。
type AIBridgeAttachmentModel struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MediaType string    `json:"media_type"`
	SHA256    string    `json:"sha256"`
	AdminID   uint64    `json:"admin_id"`
	ThreadID  string    `json:"thread_id"`
	JobID     string    `json:"job_id,omitempty"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}
