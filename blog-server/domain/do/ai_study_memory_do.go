package do

import "time"

// AIStudyMemory 按管理员和原项目关联保存训练接续状态；归档正文只用于写入独立文件。
type AIStudyMemory struct {
	AdminID           uint64        `json:"admin_id"`
	StudyID           string        `json:"study_id"`
	ProjectID         string        `json:"project_id"`
	OriginLinkID      string        `json:"origin_link_id"`
	Revision          uint64        `json:"revision"`
	Summary           string        `json:"summary"`
	Progress          string        `json:"progress"`
	PendingQuestion   string        `json:"pending_question"`
	ArchiveSHA256     string        `json:"archive_sha256"`
	UpdatedAt         time.Time     `json:"updated_at"`
	RecentTurns       []AIStudyTurn `json:"recent_turns"`
	LastSaveRequestID string        `json:"-"`
	LastSaveHash      string        `json:"-"`
	Archive           string        `json:"-"`
	ArchiveOnlyTurns  []AIStudyTurn `json:"-"` // 迟到问答仅保存完整事件，不进入当前训练进度。
	ArchivedOnly      bool          `json:"-"` // 单次写入回执标记，不随 current metadata 保存。
}

// AIStudyTurn 保留一组完整已完成问答；时间不参与请求幂等判断。
type AIStudyTurn struct {
	RequestID      string    `json:"request_id"`
	ConversationID string    `json:"conversation_id"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	CompletedAt    time.Time `json:"completed_at"`
}
