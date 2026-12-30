package result

import "time"

// ManagedArticleResult 是独立用例结果；HTTP响应由API层投影。
type ManagedArticleResult struct {
	ID            uint64     `json:"id"`
	UserID        uint64     `json:"user_id"`
	AdminID       uint64     `json:"admin_id"`
	Title         string     `json:"title"`
	Cover         string     `json:"cover"`
	Summary       string     `json:"summary"`
	Content       string     `json:"content,omitempty"`
	CategoryID    uint64     `json:"category_id"`
	TagIDs        string     `json:"tag_ids"`
	Status        int        `json:"status"`
	Sort          int        `json:"sort"`
	IsTop         int        `json:"is_top"`
	CommentStatus int        `json:"comment_status"`
	PublishAt     *time.Time `json:"publish_at"`
	CreateAt      time.Time  `json:"create_at"`
	UpdateAt      time.Time  `json:"update_at"`
}
