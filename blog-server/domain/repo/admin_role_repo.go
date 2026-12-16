package repo

import (
	"blog-server/domain/do"
	"context"
)

// AdminRoleRepo 在同一数据库事务中写账号变更与成功审计。
type AdminRoleRepo interface {
	OwnerAdminID(ctx context.Context) (uint64, error)
	CreateManagedAdmin(ctx context.Context, operatorID uint64, admin *do.AdminDO) error
	ApplyAdminChange(ctx context.Context, change *do.AdminManagementChange) error
	ListAdminRoleAudits(ctx context.Context, page, pageSize int) ([]*do.AdminRoleAudit, int64, error)
}
