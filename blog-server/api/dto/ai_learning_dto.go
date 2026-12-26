package dto

import "time"

type AILearningQuery struct {
	ConversationID string `form:"conversation_id" binding:"omitempty,min=16,max=64"`
}

// AILearningRecord 是用户明确保存的记录，不代表模型已自动评分。
type AILearningRecord struct {
	ID             string     `json:"id" binding:"required,min=16,max=64"`
	ConversationID string     `json:"conversation_id" binding:"omitempty,min=16,max=64"`
	Question       string     `json:"question" binding:"required,max=4000"`
	Answer         string     `json:"answer" binding:"max=12000"`
	Correction     string     `json:"correction" binding:"max=8000"`
	Score          *int       `json:"score,omitempty" binding:"omitempty,min=0,max=100"`
	NextStep       string     `json:"next_step" binding:"max=2000"`
	ReviewAt       *time.Time `json:"review_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type AILearningDeleteReq struct {
	ID string `json:"id" binding:"required,min=16,max=64"`
}
type AILearningView struct {
	Records []AILearningRecord `json:"records"`
}
