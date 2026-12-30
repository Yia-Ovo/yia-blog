package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/convert"
	"context"
)

// CreateUser 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userMysqlRepo) CreateUser(ctx context.Context, userModel *do.UserDO) error {
	value := convert.UserDOToModel(userModel)
	err := r.createUserModel(ctx, value)
	if err == nil && userModel != nil {
		*userModel = *convert.UserModelToDO(value)
	}
	return err
}

// FindUserByNickname 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userMysqlRepo) FindUserByNickname(ctx context.Context, nickName string) (*do.UserDO, error) {
	value, err := r.findUserByNicknameModel(ctx, nickName)
	return convert.UserModelToDO(value), err
}

// FindUserByID 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userMysqlRepo) FindUserByID(ctx context.Context, userID uint64) (*do.UserDO, error) {
	value, err := r.findUserByIDModel(ctx, userID)
	return convert.UserModelToDO(value), err
}

// FindUsersByIDs 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userMysqlRepo) FindUsersByIDs(ctx context.Context, userIDs []uint64) ([]*do.UserDO, error) {
	values, err := r.findUsersByIDsModel(ctx, userIDs)
	return convert.UserModelsToDOs(values), err
}

// GetUserFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userRedisRepo) GetUserFromRedis(ctx context.Context, userID uint64) (*do.UserDO, error) {
	value, err := r.getUserFromRedisModel(ctx, userID)
	return convert.UserModelToDO(value), err
}

// SetUserToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *userRedisRepo) SetUserToRedis(ctx context.Context, userID uint64, user *do.UserDO) error {
	return r.setUserToRedisModel(ctx, userID, convert.UserDOToModel(user))
}
