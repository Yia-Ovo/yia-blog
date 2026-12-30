package command

import "time"

// CreateArticleCommand 是独立用例输入；HTTP绑定由API层完成。
type CreateArticleCommand struct {
	Title         string
	Cover         string
	Summary       string
	Content       string
	CategoryID    uint64
	TagIDs        string
	Status        int
	Sort          int
	IsTop         int
	CommentStatus *int
	PublishAt     *time.Time
}

// UpdateArticleCommand 是独立用例输入；HTTP绑定由API层完成。
type UpdateArticleCommand struct {
	ID            uint64
	Title         string
	Cover         string
	Summary       string
	Content       string
	CategoryID    uint64
	TagIDs        string
	Status        int
	Sort          int
	IsTop         int
	CommentStatus int
	PublishAt     *time.Time
}

// ArticlePageCommand 是独立用例输入；HTTP绑定由API层完成。
type ArticlePageCommand struct {
	ExcludeIDs []uint64 // 可选排除文章ID；仅缩小列表，不影响详情或资源归属。
	PageNum    int
	PageSize   int
	Title      string
	CategoryID *uint64
	Status     *int // 公开用例始终限定已发布，不能通过筛选读取草稿。
	IsTop      *int
}
