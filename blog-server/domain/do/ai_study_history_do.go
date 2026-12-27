package do

import "time"

// AIStudyHistoryQuery 只定位已保存原文，不接受磁盘路径或账号身份。
type AIStudyHistoryQuery struct {
	QuestionNumber int
	RequestID      string
	Query          string
	Cursor         string
	Limit          int
}

// AIStudyArchiveBlock 保留一条原始消息或完整文档段，Body 不截短或改写。
type AIStudyArchiveBlock struct {
	ID                     string    `json:"id"`
	Source                 string    `json:"source"`
	Role                   string    `json:"role,omitempty"`
	Model                  string    `json:"model,omitempty"`
	Body                   string    `json:"body"`
	CreatedAt              time.Time `json:"created_at,omitempty"`
	QuestionNumbers        []int     `json:"question_numbers,omitempty"`
	RelatedQuestionNumbers []int     `json:"related_question_numbers,omitempty"`
}

// AIStudyHistoryRecord 是仓储逐条读取的原文；Archive 由领域层解析真实格式。
type AIStudyHistoryRecord struct {
	Turn    *AIStudyTurn
	Archive string
	Source  string
}

// AIStudyHistorySource 固定此次读取的原档和当前训练版本。
type AIStudyHistorySource struct {
	Revision      uint64
	StudyID       string
	ArchiveSHA256 string
}

// AIStudyHistoryUnloaded 说明整块原文超出展示容量，不能把未装载内容当作已读。
type AIStudyHistoryUnloaded struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// AIStudyHistoryPage 包含完整原文组；游标绑定查询、快照与历史内容。
type AIStudyHistoryPage struct {
	Revision      uint64                   `json:"revision"`
	StudyID       string                   `json:"study_id"`
	ArchiveSHA256 string                   `json:"archive_sha256"`
	Turns         []AIStudyTurn            `json:"turns"`
	ArchiveBlocks []AIStudyArchiveBlock    `json:"archive_blocks"`
	Unloaded      []AIStudyHistoryUnloaded `json:"unloaded"`
	NextCursor    string                   `json:"next_cursor,omitempty"`
	HasMore       bool                     `json:"has_more"`
	Complete      bool                     `json:"complete"`
}
