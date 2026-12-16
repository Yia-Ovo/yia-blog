package service

import (
	"blog-server/common/utils/logger"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"context"

	"go.uber.org/zap"
)

// ListUsersCommand 和 HTTP DTO 分离，操作者只由可信入口提供。
type ListUsersCommand struct {
	OperatorID uint64
	Page       int
	PageSize   int
}

// UpdateUserStatusCommand 仅包含账号状态用例需要的输入。
type UpdateUserStatusCommand struct {
	OperatorID uint64
	UserID     uint64
	Status     int
}

// UserManagementListResult 保留领域列表和分页结果，HTTP 层再显式投影响应字段。
type UserManagementListResult struct {
	List     []*do.UserDO
	Total    int64
	Page     int
	PageSize int
}

// UserManagementAppService 编排领域用例和用户缓存、会话清理。
type UserManagementAppService struct {
	domain *domainsvc.UserManagementDomainService
	cache  repo.UserRedisRepo
}

// NewUserManagementAppService 装配账号管理领域用例和用户缓存。
func NewUserManagementAppService(domain *domainsvc.UserManagementDomainService, cache repo.UserRedisRepo) *UserManagementAppService {
	return &UserManagementAppService{domain: domain, cache: cache}
}

// ListUsers 查询经过领域权限校验的用户列表。
func (s *UserManagementAppService) ListUsers(ctx context.Context, cmd ListUsersCommand) (*UserManagementListResult, error) {
	users, total, err := s.domain.ListUsers(ctx, cmd.OperatorID, cmd.Page, cmd.PageSize)
	if err != nil {
		return nil, err
	}
	return &UserManagementListResult{List: users, Total: total, Page: cmd.Page, PageSize: cmd.PageSize}, nil
}

// UpdateUserStatus 仅在账号状态实际变更后清理目标用户的缓存和会话。
func (s *UserManagementAppService) UpdateUserStatus(ctx context.Context, cmd UpdateUserStatusCommand) error {
	changed, err := s.domain.UpdateUserStatus(ctx, cmd.OperatorID, cmd.UserID, cmd.Status)
	if err != nil || !changed {
		return err
	}
	// DB 的 token_version 已使旧令牌失效，Redis 清理失败不回滚已生效的状态。
	if err := s.cache.DelUserFromRedis(ctx, cmd.UserID); err != nil {
		logger.Warn("[APP] 清除用户信息缓存失败", zap.Uint64("user_id", cmd.UserID), zap.Error(err))
	}
	if err := s.cache.ClearUserAllOnlineToken(ctx, cmd.UserID); err != nil {
		logger.Warn("[APP] 清除用户在线Token失败", zap.Uint64("user_id", cmd.UserID), zap.Error(err))
	}
	return nil
}
