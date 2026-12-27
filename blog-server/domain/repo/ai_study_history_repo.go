package repo

import (
	"blog-server/domain/do"
	"context"
)

// AIStudyHistoryRepo 按同一存储快照逐条提供已提交事件和原档，避免全历史驻留内存。
// 与写仓储分离，旧部署和只实现快照的兼容仓储不会冒称支持全文读取。
type AIStudyHistoryRepo interface {
	WalkStudyHistory(context.Context, uint64, string, func(do.AIStudyHistoryRecord) error) (*do.AIStudyHistorySource, error)
}
