package do

// 管理权限按固定角色分配，系统所有者由独立归属记录确认。
const (
	AdminRoleOwner  = 0
	AdminRoleNormal = 1

	// 保留历史标识供旧数据识别；2/3 不再是有效或可分配角色。
	AdminRoleOperations = AdminRoleNormal
	AdminRoleEditor     = 2
	AdminRoleModerator  = 3
)

var adminPermissionCatalog = []string{"article.read", "article.write", "comment.review", "category.manage", "users.read", "users.status", "admins.read", "admins.create", "admins.status", "admins.password", "admins.roles", "audit.read"}

// AdminPermissions 返回独立副本，未知角色没有权限。
func AdminPermissions(role int) []string {
	var permissions []string
	switch role {
	case AdminRoleOwner:
		permissions = adminPermissionCatalog
	case AdminRoleNormal:
		permissions = adminPermissionCatalog[:6]
	}
	return append([]string{}, permissions...)
}

// AdminHasPermission 只判断固定角色映射；所有者身份还需领域服务校验。
func AdminHasPermission(role int, permission string) bool {
	for _, allowed := range AdminPermissions(role) {
		if permission == allowed {
			return true
		}
	}
	return false
}

// AdminArticleScope 明确文章管理的数据范围。
func AdminArticleScope(role int) string {
	switch role {
	case AdminRoleOwner, AdminRoleNormal:
		return "all"
	default:
		return "none"
	}
}

// AdminRoleAssignable 只接受统一普通管理员，旧角色须先完成显式迁移。
func AdminRoleAssignable(role int) bool {
	return role == AdminRoleNormal
}
