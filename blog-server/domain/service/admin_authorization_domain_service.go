package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
)

// AdminAuthorizationDomainService 校验实时账号、唯一归属和固定权限点。
type AdminAuthorizationDomainService struct {
	admins repo.AdminMysqlRepo
	roles  repo.AdminRoleRepo
}

func NewAdminAuthorizationDomainService(admins repo.AdminMysqlRepo, roles repo.AdminRoleRepo) *AdminAuthorizationDomainService {
	return &AdminAuthorizationDomainService{admins: admins, roles: roles}
}

// ValidateAdmin 拒绝未知角色、禁用账号及归属不一致的旧超管。
func (s *AdminAuthorizationDomainService) ValidateAdmin(ctx context.Context, id uint64) error {
	_, err := s.validatedRole(ctx, id)
	return err
}

// RequirePermission 不信任 JWT 中的角色，也不信任前端入口。
func (s *AdminAuthorizationDomainService) RequirePermission(ctx context.Context, id uint64, permission string) error {
	_, err := s.AuthorizedRole(ctx, id, permission)
	return err
}

// AuthorizedRole 在同一账号快照上校验权限并返回数据范围所需角色，避免二次读取扩大权限。
func (s *AdminAuthorizationDomainService) AuthorizedRole(ctx context.Context, id uint64, permission string) (int, error) {
	role, err := s.validatedRole(ctx, id)
	if err != nil {
		return -1, err
	}
	if !do.AdminHasPermission(role, permission) {
		return -1, common.PermissionDeniedErr.WithMsg("当前角色没有该操作权限")
	}
	return role, nil
}

func (s *AdminAuthorizationDomainService) validatedRole(ctx context.Context, id uint64) (int, error) {
	admin, err := s.loadAdmin(ctx, id)
	if errors.Is(err, common.AdminNotFoundErr) {
		return -1, common.PermissionDeniedErr.WithMsg("管理员账号或角色不可用")
	}
	if err != nil {
		return -1, err
	}
	if err := s.validateIdentity(ctx, admin); err != nil {
		return -1, err
	}
	return admin.Role, nil
}

func (s *AdminAuthorizationDomainService) loadAdmin(ctx context.Context, id uint64) (*do.AdminDO, error) {
	if s == nil || s.admins == nil || id == 0 {
		return nil, common.PermissionDeniedErr.WithMsg("管理员权限未完成核验")
	}
	admin, err := s.admins.FindAdminByID(ctx, id)
	if err != nil {
		return nil, common.AdminQueryErr.WithErr(err)
	}
	if admin == nil || admin.ID != id || admin.DeletedAt.Valid {
		return nil, common.AdminNotFoundErr
	}
	return convert.AdminModelToDO(admin), nil
}

// validateIdentity 在登录的原快照上校验，避免旧密码验证后使用新令牌版本签发会话。
func (s *AdminAuthorizationDomainService) validateIdentity(ctx context.Context, admin *do.AdminDO) error {
	if s == nil || admin == nil || admin.ID == 0 || admin.Status != consts.AdminStatusEnabled || (admin.Role != do.AdminRoleOwner && !do.AdminRoleAssignable(admin.Role)) {
		return common.PermissionDeniedErr.WithMsg("管理员账号或角色不可用")
	}
	if admin.Role == do.AdminRoleOwner {
		if s.roles == nil {
			return common.PermissionDeniedErr.WithMsg("系统所有者归属未配置")
		}
		ownerID, err := s.roles.OwnerAdminID(ctx)
		if err != nil {
			return common.AdminQueryErr.WithMsg("系统所有者归属核验失败").WithErr(err)
		}
		if ownerID == 0 || ownerID != admin.ID {
			return common.PermissionDeniedErr.WithMsg("该账号不是当前系统所有者")
		}
	}
	return nil
}

// AuthorizedAdmin 返回同一实时账号快照和经过核验的权限，不复用Redis里的旧角色。
func (s *AdminAuthorizationDomainService) AuthorizedAdmin(ctx context.Context, id uint64) (*do.AdminDO, error) {
	admin, err := s.loadAdmin(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.validateIdentity(ctx, admin); err != nil {
		return nil, err
	}
	fillAdminAccess(admin)
	return admin, nil
}

func fillAdminAccess(admin *do.AdminDO) {
	admin.Permissions = do.AdminPermissions(admin.Role)
	admin.ArticleScope = do.AdminArticleScope(admin.Role)
	admin.IsOwner = admin.Role == do.AdminRoleOwner
}
