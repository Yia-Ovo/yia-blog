package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
)

// CategoryRepo 分类仓储接口（抽象层，不依赖具体数据库）
type CategoryMysqlRepo interface {
	// CreateCategory 创建分类
	CreateCategory(ctx context.Context, category *model.CategoryModel) error
	// ListCategoryByPage 分页查询分类
	ListCategoryByPage(ctx context.Context, query *do.CategoryQuery) ([]*model.CategoryModel, int64, error)
	// GetCategoryById 根据ID查询分类
	GetCategoryById(ctx context.Context, id uint64) (*model.CategoryModel, error)
	// UpdateCategory 部分更新分类：upd 中为 nil 的可选列不进入 UPDATE 语句，保持库中原值
	UpdateCategory(ctx context.Context, upd *do.CategoryUpdate) error
	// DeleteCategory 软删除分类
	DeleteCategory(ctx context.Context, id uint64) error
}

type CategoryRedisRepo interface {
	GetCategoryFromRedis(ctx context.Context, categoryID uint64) (*model.CategoryModel, error)
	SetCategoryToRedis(ctx context.Context, categoryID uint64, category *model.CategoryModel) error
	DelCategoryFromRedis(ctx context.Context, categoryID uint64) error
	GetCategoryListFromRedis(ctx context.Context) ([]model.CategoryModel, error)
	SetCategoryListToRedis(ctx context.Context, categoryList []model.CategoryModel) error
	DelCategoryListFromRedis(ctx context.Context) error
}
