package repo

import (
	"blog-server/domain/do"
	"context"
)

// AIProjectLinkRepo 在互斥锁内读、改并原子保存指定管理员的项目双端互通状态（Version=1）；
// 回调返回错误时不落盘。
type AIProjectLinkRepo interface {
	Update(ctx context.Context, adminID uint64, change func(*do.ProjectLinkState) error) error
}
