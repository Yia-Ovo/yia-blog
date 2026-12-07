package repo

import (
	"blog-server/domain/do"
	"context"
)

// AISharedRepo 在同一个临界区合并三端消息，失败时不保存部分结果。
type AISharedRepo interface {
	Update(context.Context, uint64, func(*do.AISharedRecord) error) error
}
