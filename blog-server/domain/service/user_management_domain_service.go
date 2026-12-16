package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
)

// UserManagementDomainService 按实时权限管理普通用户，管理员和用户账号空间独立。
type UserManagementDomainService struct {
	users         repo.UserMysqlRepo
	authorization *AdminAuthorizationDomainService
}

// NewUserManagementDomainService 装配用户仓储和实时管理员身份仓储。
func NewUserManagementDomainService(users repo.UserMysqlRepo, admins repo.AdminMysqlRepo) *UserManagementDomainService {
	return &UserManagementDomainService{users: users, authorization: NewAdminAuthorizationDomainService(admins, nil)}
}

// ConfigureAuthorization 装配与管理员入口共用的唯一归属和固定角色授权。
func (s *UserManagementDomainService) ConfigureAuthorization(auth *AdminAuthorizationDomainService) {
	s.authorization = auth
}

func (s *UserManagementDomainService) requirePermission(ctx context.Context, id uint64, permission string) error {
	if s == nil || s.authorization == nil {
		return common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	return s.authorization.RequirePermission(ctx, id, permission)
}

// ListUsers 校验实时管理员身份后返回用户管理列表。
func (s *UserManagementDomainService) ListUsers(ctx context.Context, operatorID uint64, page, pageSize int) ([]*do.UserDO, int64, error) {
	if err := s.requirePermission(ctx, operatorID, "users.read"); err != nil {
		return nil, 0, err
	}
	if page < 1 || pageSize < 1 || pageSize > 100 {
		return nil, 0, common.ParamErr.WithMsg("分页参数不合法")
	}
	if page-1 > int(^uint(0)>>1)/pageSize {
		return nil, 0, common.ParamErr.WithMsg("分页参数超出范围")
	}
	users, total, err := s.users.ListUsers(ctx, page, pageSize)
	if err != nil {
		return nil, 0, common.UserQueryErr.WithErr(err)
	}
	return users, total, nil
}

// UpdateUserStatus 启用或禁用用户；账号命名空间独立，不比较管理员和用户 ID。
// 重复状态不写入、不撤销会话；变更时用读取的状态和令牌版本约束 SQL。
func (s *UserManagementDomainService) UpdateUserStatus(ctx context.Context, operatorID, userID uint64, status int) (bool, error) {
	if err := s.requirePermission(ctx, operatorID, "users.status"); err != nil {
		return false, err
	}
	if userID == 0 || (status != consts.UserStatusEnabled && status != consts.UserStatusDisabled) {
		return false, common.ParamErr.WithMsg("用户账号状态参数不合法")
	}
	user, err := s.users.FindUserByID(ctx, userID)
	if err != nil {
		return false, common.UserQueryErr.WithErr(err)
	}
	if user == nil || user.ID == 0 || user.DeletedAt.Valid {
		return false, common.UserNotFoundErr
	}
	if user.Status != consts.UserStatusEnabled && user.Status != consts.UserStatusDisabled && user.Status != consts.UserStatusLocked {
		return false, common.UserStatusInvalidErr.WithMsg("用户当前状态不合法")
	}
	if user.Status == status {
		return false, nil
	}
	if err := s.users.UpdateUserStatus(ctx, userID, user.Status, user.TokenVersion, status); err != nil {
		if errors.Is(err, repo.ErrNoRowsAffected) {
			return false, common.UserUpdateErr.WithMsg("用户状态已变更，请刷新后重试")
		}
		return false, common.UserUpdateErr.WithErr(err)
	}
	return true, nil
}
