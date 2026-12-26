package protocol

import "time"

const DefaultStudyTopic = "gx-police-ai-exam"

// StudySnapshot 是同项目、同主题共享的服务器记忆，原生会话仅作来源。
type StudySnapshot struct {
	ArchivedOnly    bool        `json:"archived_only,omitempty"`
	OriginLinkID    string      `json:"origin_link_id"`
	ProjectID       string      `json:"project_id"`
	StudyID         string      `json:"study_id"`
	Revision        uint64      `json:"revision"`
	Summary         string      `json:"summary"`
	Progress        string      `json:"progress"`
	PendingQuestion string      `json:"pending_question"`
	ArchiveSHA256   string      `json:"archive_sha256"`
	UpdatedAt       time.Time   `json:"updated_at"`
	RecentTurns     []StudyTurn `json:"recent_turns"`
	Model           string      `json:"model"`
}

type StudyTurn struct {
	RequestID      string    `json:"request_id"`
	ConversationID string    `json:"conversation_id"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	CompletedAt    time.Time `json:"completed_at"`
}

type SaveStudyReq struct {
	OriginLinkID     string `json:"origin_link_id"`
	StudyID          string `json:"study_id"`
	RequestID        string `json:"request_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
	Summary          string `json:"summary"`
	Progress         string `json:"progress"`
	PendingQuestion  string `json:"pending_question"`
	Archive          string `json:"archive"`
}

type SaveStudyTurnReq struct {
	ExpectedRevision uint64 `json:"expected_revision"`
	OriginLinkID     string `json:"origin_link_id"`
	StudyID          string `json:"study_id"`
	RequestID        string `json:"request_id"`
	ConversationID   string `json:"conversation_id"`
	Question         string `json:"question"`
	Answer           string `json:"answer"`
}
