package service

import (
	"blog-server/common"
	"blog-server/common/utils/password"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"strings"
	"unicode/utf8"
)

// UpdateManagedAdminStatus 保留幂等状态，不因重复请求撤销会话。
func (a *AdminDomainService) UpdateManagedAdminStatus(ctx context.Context, operatorID, targetID uint64, status int) (bool, error) {
	if status != 0 && status != 1 {
		return false, common.ParamErr.WithMsg("管理员状态不合法")
	}
	if err := a.ensureCanManageAdmin(ctx, operatorID, targetID, "admins.status"); err != nil {
		return false, err
	}
	target, err := a.FindAdminByID(ctx, targetID)
	if err != nil {
		return false, err
	}
	if target.Status == status {
		return false, nil
	}
	return a.applyManagedChange(ctx, &do.AdminManagementChange{OperatorID: operatorID, TargetID: targetID, ExpectedRole: target.Role, ExpectedStatus: target.Status, ExpectedTokenVersion: target.TokenVersion, Status: &status, Action: "admin.status"})
}

func (a *AdminDomainService) resetManagedPassword(ctx context.Context, operatorID, targetID uint64, newPassword string) error {
	if msg := password.CheckPasswordFormat("", newPassword); msg != "" {
		return common.UserNewPasswordInvalidErr.WithMsg(msg)
	}
	if err := a.ensureCanManageAdmin(ctx, operatorID, targetID, "admins.password"); err != nil {
		return err
	}
	target, err := a.FindAdminByID(ctx, targetID)
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return common.PasswordEncryptError
	}
	hashString := string(hash)
	_, err = a.applyManagedChange(ctx, &do.AdminManagementChange{OperatorID: operatorID, TargetID: targetID, ExpectedRole: target.Role, ExpectedStatus: target.Status, ExpectedTokenVersion: target.TokenVersion, PasswordHash: &hashString, Action: "admin.password"})
	return err
}

func (a *AdminDomainService) applyManagedChange(ctx context.Context, change *do.AdminManagementChange) (bool, error) {
	if a.roles == nil {
		return false, common.PermissionDeniedErr.WithMsg("角色审计仓储未配置")
	}
	if err := a.roles.ApplyAdminChange(ctx, change); err != nil {
		if errors.Is(err, repo.ErrNoRowsAffected) {
			return false, common.AdminConcurrentModifyErr.WithMsg("目标管理员已变化，请刷新后重试")
		}
		return false, common.AdminUpdateErr.WithErr(err)
	}
	return true, nil
}

func validateManagedAdminCredentials(name, pwd string) error {
	if !utf8.ValidString(name) || name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 16 || strings.ContainsAny(name, "\r\n\x00") {
		return common.ParamErr.WithMsg("管理员账号名称不合法")
	}
	if msg := password.CheckPasswordFormat("", pwd); msg != "" {
		return common.UserNewPasswordInvalidErr.WithMsg(msg)
	}
	return nil
}

// ListAdminRoleAudits 仅所有者可读取不可编辑的成功操作审计。
func (a *AdminDomainService) ListAdminRoleAudits(ctx context.Context, operatorID uint64, page, pageSize int) ([]*do.AdminRoleAudit, int64, error) {
	if err := a.RequirePermission(ctx, operatorID, "audit.read"); err != nil {
		return nil, 0, err
	}
	if page < 1 || pageSize < 1 || pageSize > 100 || page-1 > int(^uint(0)>>1)/pageSize {
		return nil, 0, common.ParamErr
	}
	if a.roles == nil {
		return nil, 0, common.PermissionDeniedErr.WithMsg("角色审计仓储未配置")
	}
	list, total, err := a.roles.ListAdminRoleAudits(ctx, page, pageSize)
	if err != nil {
		return nil, 0, common.AdminQueryErr.WithErr(err)
	}
	return list, total, nil
}
