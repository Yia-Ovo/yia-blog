package model

import "time"

// AIStudyMemoryModel 是 current 的持久化数据；字段顺序兼容 version 1 存档。
// 幂等键由外层磁盘信封保存，原档和单次归档回执不写入 current state。
type AIStudyMemoryModel struct {
	AdminID         uint64             `json:"admin_id"`
	StudyID         string             `json:"study_id"`
	ProjectID       string             `json:"project_id"`
	OriginLinkID    string             `json:"origin_link_id"`
	Revision        uint64             `json:"revision"`
	Summary         string             `json:"summary"`
	Progress        string             `json:"progress"`
	PendingQuestion string             `json:"pending_question"`
	ArchiveSHA256   string             `json:"archive_sha256"`
	UpdatedAt       time.Time          `json:"updated_at"`
	RecentTurns     []AIStudyTurnModel `json:"recent_turns"`
}

// AIStudyTurnModel 保持旧问答事件字段及顺序，避免改变已有 commit SHA。
type AIStudyTurnModel struct {
	RequestID      string    `json:"request_id"`
	ConversationID string    `json:"conversation_id"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	CompletedAt    time.Time `json:"completed_at"`
}
