package repo

import (
	"blog-server/domain/do"
	"context"
)

type AIBridgeRepo interface {
	Update(context.Context, uint64, func(*do.AIBridgeState) error) error
}
