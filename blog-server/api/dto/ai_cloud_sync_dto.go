package dto

import "time"

type AICloudSyncReq struct {
	Cursor string `json:"cursor,omitempty" binding:"max=512"`
	After  string `json:"after"`
	Limit  int    `json:"limit"`
}

type AICloudSyncMessageDTO struct {
	ID       string    `json:"id"`
	ModelKey string    `json:"model_key,omitempty"`
	Role     string    `json:"role"`
	Content  string    `json:"content"`
	CreateAt time.Time `json:"create_at"`
}

type AICloudSyncConversationDTO struct {
	ID       string                  `json:"id"`
	Title    string                  `json:"title"`
	ModelKey string                  `json:"model_key,omitempty"`
	UpdateAt time.Time               `json:"update_at"`
	Messages []AICloudSyncMessageDTO `json:"messages"`
}

type AICloudSyncResp struct {
	Cursor           string                       `json:"cursor,omitempty"`
	MetadataComplete bool                         `json:"metadata_complete"`
	LearningRecords  []AILearningRecord           `json:"learning_records"`
	ProjectMemory    string                       `json:"project_memory"`
	Conversations    []AICloudSyncConversationDTO `json:"conversations"`
	LatestAt         string                       `json:"latest_at,omitempty"`
	HasMore          bool                         `json:"has_more"`
}
