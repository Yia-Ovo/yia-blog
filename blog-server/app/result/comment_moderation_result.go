package result

import "time"

// ManagedCommentResult 是独立用例结果；HTTP响应由API层投影。
type ManagedCommentResult struct {
	ID        uint64    `json:"id"`
	ArticleID uint64    `json:"article_id"`
	ParentID  uint64    `json:"parent_id"`
	Nickname  string    `json:"nickname"`
	Avatar    string    `json:"avatar"`
	Content   string    `json:"content"`
	Status    int       `json:"status"`
	Likes     int       `json:"likes"`
	CreateAt  time.Time `json:"create_at"`
	UpdateAt  time.Time `json:"update_at"`
}
