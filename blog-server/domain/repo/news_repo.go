package repo

import (
	"blog-server/domain/do"
	"context"
)

// NewsFeedRepo 只读取领域声明的固定官方订阅。
type NewsFeedRepo interface {
	Fetch(context.Context, do.NewsSource) ([]do.NewsFeedEntry, error)
}

// NewsSnapshotRepo 保存公开资讯快照，缺少文件返回空快照。
type NewsSnapshotRepo interface {
	Load(context.Context) (do.NewsSnapshot, error)
	Save(context.Context, do.NewsSnapshot) error
}
