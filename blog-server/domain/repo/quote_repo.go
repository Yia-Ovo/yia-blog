package repo

import (
	"blog-server/domain/do"
	"context"
)

// QuoteProvider 是外部名言服务的数据端口；Domain 不依赖 HTTP 实现。
type QuoteProvider interface {
	FetchDaily(ctx context.Context, date string) (*do.QuoteDO, error)
	FetchRandom(ctx context.Context, exclude string) (*do.QuoteDO, error)
}
