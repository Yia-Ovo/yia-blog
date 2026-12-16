package service

import (
	"blog-server/common"
	"context"
)

// contentAdminRole 读取现行授权和角色；所有者资格也由统一领域授权核验。
// 身份不来自客户端角色字段，绕过 HTTP 的用例仍遵守相同权限。
func contentAdminRole(ctx context.Context, admins *AdminDomainService, adminID uint64, permission string) (int, error) {
	if adminID == 0 {
		return 0, common.LoginNotLoginErr
	}
	if admins == nil {
		return 0, common.PermissionDeniedErr
	}
	// 权限与数据范围来自同一次账号快照，避免角色并发变更扩大文章范围。
	return admins.AuthorizedRole(ctx, adminID, permission)
}
