package model

import "time"

type AILearningRecordModel struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id,omitempty"`
	Question       string     `json:"question"`
	Answer         string     `json:"answer"`
	Correction     string     `json:"correction"`
	Score          *int       `json:"score,omitempty"`
	NextStep       string     `json:"next_step"`
	ReviewAt       *time.Time `json:"review_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// AIStateModel 保存私有运行数据，不属于公开博客内容，不参与 GORM 建表。
type AIStateModel struct {
	Version          int                     `json:"version"`
	AdminID          uint64                  `json:"admin_id"`
	PrivateKnowledge bool                    `json:"private_knowledge"`
	Memory           string                  `json:"memory"`
	GeneralMemory    string                  `json:"general_memory"`
	Day              string                  `json:"day"`
	Requests         int                     `json:"requests"`
	RecentRequests   []time.Time             `json:"recent_requests"`
	Conversations    []AIConversationModel   `json:"conversations"`
	LearningRecords  []AILearningRecordModel `json:"learning_records,omitempty"`
}

type AIConversationModel struct {
	StudyID             string           `json:"study_id,omitempty"`
	OriginLinkProjectID string           `json:"origin_link_project_id,omitempty"`
	OriginLinkID        string           `json:"origin_link_id,omitempty"`
	OriginLinkContext   string           `json:"origin_link_context,omitempty"`
	OriginLinkUpdatedAt time.Time        `json:"origin_link_updated_at,omitempty"`
	ForkSnapshotID      string           `json:"fork_snapshot_id,omitempty"`
	ForkNotes           string           `json:"fork_notes,omitempty"`
	SharedRecordID      string           `json:"shared_record_id,omitempty"`
	ModelKey            string           `json:"model_key,omitempty"`
	OriginImportID      string           `json:"origin_import_id,omitempty"`
	ContextMode         string           `json:"context_mode"`
	ID                  string           `json:"id"`
	Title               string           `json:"title"`
	UpdateAt            time.Time        `json:"update_at"`
	Messages            []AIMessageModel `json:"messages"`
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
