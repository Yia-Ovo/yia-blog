package repo

import (
	"blog-server/domain/do"
	"context"
)

// CategoryRepo 分类仓储接口（抽象层，不依赖具体数据库）
type CategoryMysqlRepo interface {
	// CreateCategory 创建分类
	CreateCategory(ctx context.Context, category *do.CategoryDO) error
	// ListCategoryByPage 分页查询分类
	ListCategoryByPage(ctx context.Context, query *do.CategoryQuery) ([]*do.CategoryDO, int64, error)
	// GetCategoryById 根据ID查询分类
	GetCategoryById(ctx context.Context, id uint64) (*do.CategoryDO, error)
	// UpdateCategory 部分更新分类：upd 中为 nil 的可选列不进入 UPDATE 语句，保持库中原值
	UpdateCategory(ctx context.Context, upd *do.CategoryUpdate) error
	// DeleteCategory 软删除分类
	DeleteCategory(ctx context.Context, id uint64) error
}

type CategoryRedisRepo interface {
	GetCategoryFromRedis(ctx context.Context, categoryID uint64) (*do.CategoryDO, error)
	SetCategoryToRedis(ctx context.Context, categoryID uint64, category *do.CategoryDO) error
	DelCategoryFromRedis(ctx context.Context, categoryID uint64) error
	GetCategoryListFromRedis(ctx context.Context) ([]do.CategoryDO, error)
	SetCategoryListToRedis(ctx context.Context, categoryList []do.CategoryDO) error
	DelCategoryListFromRedis(ctx context.Context) error
}
