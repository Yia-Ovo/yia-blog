package repo

import (
	"blog-server/domain/do"
	"context"
	"errors"
)

var ErrAIForkNotFound = errors.New("fork snapshot not found")

type AIForkRepo interface {
	Get(context.Context, uint64, string) (*do.AIForkSnapshot, error)
	Put(context.Context, *do.AIForkSnapshot) error
}
