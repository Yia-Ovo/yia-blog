package do

import (
	"reflect"
	"testing"
)

func TestUnifiedAdministratorPermissionsAndLegacyRejection(t *testing.T) {
	want := []string{"article.read", "article.write", "comment.review", "category.manage", "users.read", "users.status"}
	if got := AdminPermissions(AdminRoleNormal); !reflect.DeepEqual(got, want) || AdminArticleScope(AdminRoleNormal) != "all" || !AdminRoleAssignable(AdminRoleNormal) {
		t.Fatalf("normal permissions=%v scope=%s", got, AdminArticleScope(AdminRoleNormal))
	}
	for _, role := range []int{-1, AdminRoleEditor, AdminRoleModerator, 9} {
		if len(AdminPermissions(role)) != 0 || AdminArticleScope(role) != "none" || AdminRoleAssignable(role) {
			t.Fatalf("legacy/unknown role %d received permissions", role)
		}
	}
	for _, permission := range []string{"admins.read", "admins.create", "admins.status", "admins.password", "admins.roles", "audit.read"} {
		if AdminHasPermission(AdminRoleNormal, permission) || !AdminHasPermission(AdminRoleOwner, permission) {
			t.Fatalf("owner permission %s assigned incorrectly", permission)
		}
	}
	if AdminRoleAssignable(AdminRoleOwner) {
		t.Fatal("owner can be assigned through ordinary role APIs")
	}
}

func TestAdminPermissionsReturnIndependentCopy(t *testing.T) {
	permissions := AdminPermissions(AdminRoleNormal)
	permissions[0] = "admins.create"
	if AdminHasPermission(AdminRoleNormal, "admins.create") || !AdminHasPermission(AdminRoleNormal, "article.read") {
		t.Fatal("caller changed shared role permissions")
	}
}
