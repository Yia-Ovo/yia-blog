package dto

import "time"

// AIStudyQuery 只接受已保存项目来源，不接受账号或磁盘路径。
type AIStudyQuery struct {
	OriginLinkID string `form:"origin_link_id" binding:"required,min=16,max=64"`
	StudyID      string `form:"study_id" binding:"omitempty,max=96"`
}

// AIStudySaveReq 提交完整原档及用户确认的接续点，版本零表示首次保存。
type AIStudySaveReq struct {
	StudyID          string  `json:"study_id" binding:"omitempty,max=96"`
	OriginLinkID     string  `json:"origin_link_id" binding:"required,min=16,max=64"`
	RequestID        string  `json:"request_id" binding:"required,min=16,max=64"`
	ExpectedRevision *uint64 `json:"expected_revision" binding:"required"`
	Summary          string  `json:"summary" binding:"max=4000"`
	Progress         string  `json:"progress" binding:"max=2000"`
	PendingQuestion  string  `json:"pending_question" binding:"max=12000"`
	Archive          string  `json:"archive" binding:"required"`
}

type AIStudyTurn struct {
	RequestID      string    `json:"request_id"`
	ConversationID string    `json:"conversation_id"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	CompletedAt    time.Time `json:"completed_at"`
}

// AIStudyTurnReq 是设备已完成问答；完成时间只由服务器填写。
type AIStudyTurnReq struct {
	ExpectedRevision *uint64 `json:"expected_revision" binding:"required"`
	OriginLinkID     string  `json:"origin_link_id" binding:"required,min=16,max=64"`
	StudyID          string  `json:"study_id" binding:"required,max=96"`
	RequestID        string  `json:"request_id" binding:"required,min=16,max=64"`
	ConversationID   string  `json:"conversation_id" binding:"required,max=128"`
	Question         string  `json:"question" binding:"required,max=4000"`
	Answer           string  `json:"answer" binding:"required,max=12000"`
}

// AIStudySnapshot 是有界只读视图，不包含完整原档、内部幂等键或账号。
type AIStudySnapshot struct {
	ArchivedOnly    bool          `json:"archived_only,omitempty"`
	StudyID         string        `json:"study_id"`
	ProjectID       string        `json:"project_id"`
	OriginLinkID    string        `json:"origin_link_id"`
	Revision        uint64        `json:"revision"`
	Summary         string        `json:"summary"`
	Progress        string        `json:"progress"`
	PendingQuestion string        `json:"pending_question"`
	ArchiveSHA256   string        `json:"archive_sha256"`
	UpdatedAt       time.Time     `json:"updated_at"`
	RecentTurns     []AIStudyTurn `json:"recent_turns"`
	Model           string        `json:"model"`
}
