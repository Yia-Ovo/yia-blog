package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/convert"
	"context"
)

// CreateAdmin 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminMysqlRepo) CreateAdmin(ctx context.Context, adminModel *do.AdminDO) error {
	value := convert.AdminDOToModel(adminModel)
	err := r.createAdminModel(ctx, value)
	if err == nil && adminModel != nil {
		saved := convert.AdminModelToDO(value)
		saved.Permissions, saved.ArticleScope, saved.IsOwner = adminModel.Permissions, adminModel.ArticleScope, adminModel.IsOwner
		*adminModel = *saved
	}
	return err
}

// FindAdminByName 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminMysqlRepo) FindAdminByName(ctx context.Context, adminName string) (*do.AdminDO, error) {
	value, err := r.findAdminByNameModel(ctx, adminName)
	return convert.AdminModelToDO(value), err
}

// FindAdminByID 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminMysqlRepo) FindAdminByID(ctx context.Context, adminID uint64) (*do.AdminDO, error) {
	value, err := r.findAdminByIDModel(ctx, adminID)
	return convert.AdminModelToDO(value), err
}

// FindAdminsByIDs 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminMysqlRepo) FindAdminsByIDs(ctx context.Context, adminIDs []uint64) ([]*do.AdminDO, error) {
	values, err := r.findAdminsByIDsModel(ctx, adminIDs)
	return convert.AdminModelsToDOs(values), err
}

// ListAdmin 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminMysqlRepo) ListAdmin(ctx context.Context, page, pageSize int) ([]*do.AdminDO, int64, error) {
	values, total, err := r.listAdminModel(ctx, page, pageSize)
	return convert.AdminModelsToDOs(values), total, err
}

// GetAdminFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminRedisRepo) GetAdminFromRedis(ctx context.Context, adminID uint64) (*do.AdminDO, error) {
	value, err := r.getAdminFromRedisModel(ctx, adminID)
	return convert.AdminModelToDO(value), err
}

// SetAdminToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *adminRedisRepo) SetAdminToRedis(ctx context.Context, adminID uint64, admin *do.AdminDO) error {
	return r.setAdminToRedisModel(ctx, adminID, convert.AdminDOToModel(admin))
}
