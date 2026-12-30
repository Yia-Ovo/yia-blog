package result

import "time"

// CommentResult 是独立用例结果；HTTP响应由API层投影。
type CommentResult struct {
	ID        uint64    `json:"id"`         // 评论ID
	ArticleID uint64    `json:"article_id"` // 所属文章ID
	ParentID  uint64    `json:"parent_id"`  // 0 表示顶级评论，非 0 表示回复的父评论ID
	Nickname  string    `json:"nickname"`   // 作者昵称快照
	Avatar    string    `json:"avatar"`     // 作者头像快照
	Content   string    `json:"content"`    // 评论正文
	Likes     int       `json:"likes"`      // 点赞数
	CreateAt  time.Time `json:"create_at"`  // 评论创建时间
}
