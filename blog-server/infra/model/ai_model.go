package model

import "time"

// AIStateModel 保存私有运行数据，不属于公开博客内容，不参与 GORM 建表。
type AIStateModel struct {
	Version          int                   `json:"version"`
	AdminID          uint64                `json:"admin_id"`
	PrivateKnowledge bool                  `json:"private_knowledge"`
	Memory           string                `json:"memory"`
	GeneralMemory    string                `json:"general_memory"`
	Day              string                `json:"day"`
	Requests         int                   `json:"requests"`
	RecentRequests   []time.Time           `json:"recent_requests"`
	Conversations    []AIConversationModel `json:"conversations"`
}

type AIConversationModel struct {
	ForkSnapshotID string           `json:"fork_snapshot_id,omitempty"`
	ForkNotes      string           `json:"fork_notes,omitempty"`
	SharedRecordID string           `json:"shared_record_id,omitempty"`
	ModelKey       string           `json:"model_key,omitempty"`
	OriginImportID string           `json:"origin_import_id,omitempty"`
	ContextMode    string           `json:"context_mode"`
	ID             string           `json:"id"`
	Title          string           `json:"title"`
	UpdateAt       time.Time        `json:"update_at"`
	Messages       []AIMessageModel `json:"messages"`
}

type AIMessageModel struct {
	ID          string              `json:"id"`
	RequestID   string              `json:"request_id"`
	ModelKey    string              `json:"model_key,omitempty"`
	Role        string              `json:"role"`
	Content     string              `json:"content"`
	Status      string              `json:"status"`
	CreateAt    time.Time           `json:"create_at"`
	Sources     []AISourceModel     `json:"sources"`
	Attachments []AIAttachmentModel `json:"attachments,omitempty"`
}

// AIAttachmentModel 跟随私有状态原子保存，删除对话时一并删除，不公开静态访问地址。
type AIAttachmentModel struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type AISourceModel struct {
	Path      string    `json:"path"`
	Line      int       `json:"line"`
	UpdatedAt time.Time `json:"updated_at"`
	Excerpt   string    `json:"excerpt"`
}
