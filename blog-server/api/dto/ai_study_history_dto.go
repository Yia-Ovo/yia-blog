package dto

import "time"

// AIStudyHistoryQuery 只接受原文索引条件，分页不会截短记录正文。
type AIStudyHistoryQuery struct {
	OriginLinkID   string `form:"origin_link_id" binding:"required,min=16,max=64"`
	StudyID        string `form:"study_id" binding:"omitempty,max=96"`
	QuestionNumber int    `form:"question_number" binding:"min=0,max=999999"`
	RequestID      string `form:"request_id" binding:"omitempty,min=16,max=64"`
	Query          string `form:"q" binding:"max=200"`
	Cursor         string `form:"cursor" binding:"max=1024"`
	Limit          int    `form:"limit" binding:"min=0,max=20"`
}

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

type AIStudyHistoryUnloaded struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// AIStudyHistoryPage 是完整原文的只读视图，不携带存储路径、账号或幂等凭据。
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
