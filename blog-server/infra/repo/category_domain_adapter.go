package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/convert"
	"context"
)

// CreateCategory 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *categoryMysqlRepo) CreateCategory(ctx context.Context, category *do.CategoryDO) error {
	value := convert.CategoryDOToModel(category)
	err := r.createCategoryModel(ctx, value)
	if err == nil && category != nil {
		*category = *convert.CategoryModelToDO(value)
	}
	return err
}

// ListCategoryByPage 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *categoryMysqlRepo) ListCategoryByPage(ctx context.Context, query *do.CategoryQuery) ([]*do.CategoryDO, int64, error) {
	values, total, err := r.listCategoryByPageModel(ctx, query)
	return convert.CategoryModelsToDOs(values), total, err
}

// GetCategoryById 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *categoryMysqlRepo) GetCategoryById(ctx context.Context, id uint64) (*do.CategoryDO, error) {
	value, err := r.getCategoryByIdModel(ctx, id)
	return convert.CategoryModelToDO(value), err
}

// GetCategoryFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *CategoryRedisRepo) GetCategoryFromRedis(ctx context.Context, categoryID uint64) (*do.CategoryDO, error) {
	value, err := r.getCategoryFromRedisModel(ctx, categoryID)
	return convert.CategoryModelToDO(value), err
}

// SetCategoryToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *CategoryRedisRepo) SetCategoryToRedis(ctx context.Context, categoryID uint64, category *do.CategoryDO) error {
	return r.setCategoryToRedisModel(ctx, categoryID, convert.CategoryDOToModel(category))
}

// GetCategoryListFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *CategoryRedisRepo) GetCategoryListFromRedis(ctx context.Context) ([]do.CategoryDO, error) {
	values, err := r.getCategoryListFromRedisModel(ctx)
	return convert.CategoryModelValuesToDOs(values), err
}

// SetCategoryListToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *CategoryRedisRepo) SetCategoryListToRedis(ctx context.Context, categoryList []do.CategoryDO) error {
	return r.setCategoryListToRedisModel(ctx, convert.CategoryDOValuesToModels(categoryList))
}
