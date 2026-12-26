package repo

import (
	"blog-server/domain/do"
	"context"
)

// AIStudyMemoryRepo 在锁内读取并原子更新一份训练状态，归档和历史问答不随近期上下文裁剪。
type AIStudyMemoryRepo interface {
	Update(context.Context, uint64, string, func(*do.AIStudyMemory) error) error
}
