package model

import "time"

type LearningPositionModel struct {
	DocumentID string    `json:"document_id"`
	Revision   string    `json:"revision"`
	Percent    int       `json:"percent"`
	Completed  bool      `json:"completed"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// LearningStateModel 是私有文件格式，与管理员聊天状态分开保存。
type LearningStateModel struct {
	Version   int                              `json:"version"`
	AdminID   uint64                           `json:"admin_id"`
	Positions map[string]LearningPositionModel `json:"positions"`
}
