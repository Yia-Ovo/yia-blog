package repo

import (
	"blog-server/domain/do"
	"context"
)

// LearningDocumentRepo 返回有界资料快照；客户端不能提交磁盘路径。
type LearningDocumentRepo interface {
	Documents(context.Context) ([]do.LearningDocument, error)
}

type LearningProgressRepo interface {
	Update(context.Context, uint64, func(*do.LearningState) error) error
}
