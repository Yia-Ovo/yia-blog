package dto

import "time"

type LearningDocument struct {
	ID        string            `json:"id"`
	Path      string            `json:"path"`
	Title     string            `json:"title"`
	Category  string            `json:"category"`
	Format    string            `json:"format"`
	Revision  string            `json:"revision"`
	Content   string            `json:"content,omitempty"`
	UpdatedAt time.Time         `json:"updated_at"`
	Progress  *LearningPosition `json:"progress,omitempty"`
}

type LearningPosition struct {
	DocumentID string    `json:"document_id"`
	Revision   string    `json:"revision"`
	Percent    int       `json:"percent"`
	Completed  bool      `json:"completed"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type LearningList struct {
	Documents []LearningDocument `json:"documents"`
}

// LearningProgressReq 不接受账号ID或文件路径；身份来自管理员鉴权态。
type LearningProgressReq struct {
	ID        string `json:"id" binding:"required,len=64"`
	Revision  string `json:"revision" binding:"required,len=64"`
	Percent   int    `json:"percent" binding:"gte=0,lte=100"`
	Completed bool   `json:"completed"`
}
