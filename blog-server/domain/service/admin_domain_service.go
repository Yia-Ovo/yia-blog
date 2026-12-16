package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/common/utils/logger"
	"blog-server/common/utils/password"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

type AdminDomainService struct {
	adminMysqlRepo repo.AdminMysqlRepo
	authorization  *AdminAuthorizationDomainService
	roles          repo.AdminRoleRepo
}

func NewAdminDomainService(adminMysqlRepo repo.AdminMysqlRepo) *AdminDomainService {
	return &AdminDomainService{adminMysqlRepo: adminMysqlRepo}
}

// ConfigureRoleManagement 在IOC中装配唯一归属、权限和事务审计仓储。
func (a *AdminDomainService) ConfigureRoleManagement(auth *AdminAuthorizationDomainService, roles repo.AdminRoleRepo) {
	a.authorization, a.roles = auth, roles
}
func (a *AdminDomainService) ConfigureAuthorization(auth *AdminAuthorizationDomainService) {
	a.authorization = auth
}
func (a *AdminDomainService) RequirePermission(ctx context.Context, id uint64, permission string) error {
	if a == nil || a.authorization == nil {
		return common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	return a.authorization.RequirePermission(ctx, id, permission)
}

// AuthorizedRole 在单次权限快照中返回资源范围所需角色。
func (a *AdminDomainService) AuthorizedRole(ctx context.Context, id uint64, permission string) (int, error) {
	if a == nil || a.authorization == nil {
		return -1, common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	return a.authorization.AuthorizedRole(ctx, id, permission)
}

// GetAdminProfile 始终核验实时权限；信息缓存不能决定角色与所有者身份。
func (a *AdminDomainService) GetAdminProfile(ctx context.Context, id uint64) (*do.AdminDO, error) {
	if a == nil || a.authorization == nil {
		return nil, common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	return a.authorization.AuthorizedAdmin(ctx, id)
}
func (a *AdminDomainService) ValidateAdmin(ctx context.Context, id uint64) error {
	if a == nil || a.authorization == nil {
		return common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	return a.authorization.ValidateAdmin(ctx, id)
}

// Login 管理员登录
func (a *AdminDomainService) Login(ctx context.Context, adminName string, password string) (*do.AdminDO, error) {
	if adminName == "" || password == "" {
		logger.Warn("[DOMAIN] 管理员登录参数为空")
		return nil, common.LoginParamEmptyErr
	}

	adminModel, err := a.adminMysqlRepo.FindAdminByName(ctx, adminName)
	if err != nil {
		logger.Warn("[DOMAIN] 管理员查询失败", zap.Error(err), zap.String("admin_name", adminName))
		return nil, common.AdminQueryErr.WithErr(err)
	}
	if adminModel == nil || adminModel.DeletedAt.Valid {
		return nil, common.LoginPasswordErr
	}

	adminDO := convert.AdminModelToDO(adminModel)

	// 状态校验
	if adminDO.Status != consts.AdminStatusEnabled {
		return nil, common.AdminAccountDisabledErr
	}

	// 密码校验
	if err := bcrypt.CompareHashAndPassword([]byte(adminDO.Password), []byte(password)); err != nil {
		return nil, common.LoginPasswordErr
	}
	if a.authorization == nil {
		return nil, common.PermissionDeniedErr.WithMsg("管理员权限服务未配置")
	}
	if err := a.authorization.validateIdentity(ctx, adminDO); err != nil {
		return nil, err
	}
	fillAdminAccess(adminDO)

	loginAt := time.Now()
	_ = a.adminMysqlRepo.UpdateLastLoginInfo(ctx, adminDO.ID, &loginAt)
	adminDO.LastLoginAt = &loginAt
	return adminDO, nil
}

// UpdatePWD 修改密码
func (a *AdminDomainService) UpdatePWD(ctx context.Context, adminId uint64, newPassword, oldPassword string) error {
	adminDO, err := a.GetAdminProfile(ctx, adminId)
	if err != nil {
		return err
	}
	if msg := password.CheckPasswordFormat(oldPassword, newPassword); msg != "" {
		return common.UserNewPasswordInvalidErr.WithMsg(msg)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(adminDO.Password), []byte(oldPassword)); err != nil {
		return common.UserOldPasswordErr
	}

	if newPassword == oldPassword {
		return common.UserPasswordSameError
	}

	hashPwd, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		logger.Warn("[DOMAIN] 密码加密失败", zap.Error(err))
		return common.PasswordEncryptError
	}

	if err := a.adminMysqlRepo.UpdatePWD(ctx, adminId, string(hashPwd)); err != nil {
		logger.Warn("[DOMAIN] 密码更新失败", zap.Error(err), zap.Uint64("admin_id", adminId))
		return common.UpdatePasswordError
	}
	return nil
}

// UpdateAdminInfo 校验管理员资料更新，nil 字段保持不变，空字符串可清空非账号字段。
// Repo 直接接收部分更新，不把读取时的旧值重新写回，也不改变角色、状态或登录态。
func (a *AdminDomainService) UpdateAdminInfo(ctx context.Context, adminId uint64, data *do.AdminInfoUpdate) error {
	if data == nil || adminId == 0 {
		logger.Warn("[DOMAIN] 更新管理员信息失败：更新数据为空", zap.Uint64("admin_id", adminId))
		return common.ParamErr
	}
	if data.AdminName != nil && *data.AdminName == "" {
		return common.ParamErr.WithMsg("管理员账号不能为空")
	}
	if _, err := a.GetAdminProfile(ctx, adminId); err != nil {
		return err
	}

	if err := a.adminMysqlRepo.UpdateAdminInfo(ctx, adminId, data); err != nil {
		logger.Warn("[DOMAIN] 管理员信息更新失败", zap.Error(err), zap.Uint64("admin_id", adminId))
		return common.AdminUpdateErr
	}
	return nil
}

// UpdateAdminRole 变更管理员角色。
// operatorID 是操作者（来自鉴权态），targetID 是被操作对象。
// 权限不变量由 ensureCanManageAdmin 统一保证：操作者须为启用的系统所有者、不能操作自己、目标须为可分配角色。
// 只接受统一普通管理员角色1；旧2/3须通过显式迁移归一，相同角色返回changed=false，
// App 据此保留缓存和在线令牌，避免未发生变更也强制登出。
func (a *AdminDomainService) UpdateAdminRole(ctx context.Context, operatorID uint64, targetID uint64, role int) (changed bool, err error) {
	if operatorID == targetID {
		return false, common.AdminChangeSelfRoleErr
	}
	if err := a.ensureCanManageAdmin(ctx, operatorID, targetID, "admins.roles"); err != nil {
		return false, err
	}

	if !do.AdminRoleAssignable(role) {
		return false, common.AdminRoleInvalidErr
	}
	target, err := a.FindAdminByID(ctx, targetID)
	if err != nil {
		return false, err
	}
	if role == target.Role {
		return false, nil
	}
	return a.applyManagedChange(ctx, &do.AdminManagementChange{OperatorID: operatorID, TargetID: targetID, ExpectedRole: target.Role, ExpectedStatus: target.Status, ExpectedTokenVersion: target.TokenVersion, Role: &role, Action: "admin.role"})
}

// CreateAdmin 拒绝缺少操作者的旧创建入口，首次初始化使用独立受控用例。
func (a *AdminDomainService) CreateAdmin(ctx context.Context, name, pwd string, role int) (*do.AdminDO, error) {
	if !do.AdminRoleAssignable(role) {
		return nil, common.AdminRoleInvalidErr
	}
	return nil, common.PermissionDeniedErr.WithMsg("创建管理员必须提供经过核验的系统所有者")
}

// createInitialAdmin 只由持有初始化锁且确认空库的Bootstrap用例调用。
func (a *AdminDomainService) createInitialAdmin(ctx context.Context, name, pwd string) (*do.AdminDO, error) {
	return a.createAdminIdentity(ctx, name, pwd, consts.AdminRoleSuper, 0)
}

// CreateManagedAdmin 只允许系统所有者创建可撤销的预置角色。
func (a *AdminDomainService) CreateManagedAdmin(ctx context.Context, operatorID uint64, name, pwd string, role int) (*do.AdminDO, error) {
	if !do.AdminRoleAssignable(role) {
		return nil, common.AdminRoleInvalidErr
	}
	if err := a.RequirePermission(ctx, operatorID, "admins.create"); err != nil {
		return nil, err
	}
	if err := validateManagedAdminCredentials(name, pwd); err != nil {
		return nil, err
	}
	if a.roles == nil {
		return nil, common.PermissionDeniedErr.WithMsg("角色审计仓储未配置")
	}
	return a.createAdminIdentity(ctx, name, pwd, role, operatorID)
}

func (a *AdminDomainService) createAdminIdentity(ctx context.Context, name, pwd string, role int, operatorID uint64) (*do.AdminDO, error) {
	_, err := a.FindAdminByName(ctx, name)
	if err == nil {
		logger.Warn("[DOMAIN] 管理员已存在", zap.String("admin_name", name))
		return nil, common.AdminAlreadyExistErr
	}
	if !errors.Is(err, common.AdminNotFoundErr) {
		return nil, err
	}

	hashPwd, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		logger.Warn("[DOMAIN] 密码加密失败", zap.Error(err))
		return nil, common.PasswordEncryptError
	}

	adminDO := &do.AdminDO{
		AdminName: name,
		Password:  string(hashPwd),
		Role:      role,
		Status:    consts.AdminStatusEnabled,
		CreateAt:  time.Now(),
		UpdateAt:  time.Now(),
	}

	var createErr error
	if operatorID == 0 {
		identity := convert.AdminDOToModel(adminDO)
		createErr = a.adminMysqlRepo.CreateAdmin(ctx, identity)
		if createErr == nil {
			adminDO.ID = identity.ID
		}
	} else {
		createErr = a.roles.CreateManagedAdmin(ctx, operatorID, adminDO)
	}
	if createErr != nil {
		logger.Warn("[DOMAIN] 创建管理员失败", zap.Error(createErr), zap.String("admin_name", name))
		return nil, common.AdminCreateErr
	}
	return adminDO, nil
}

// FindAdminByID ID 查询
func (a *AdminDomainService) FindAdminByID(ctx context.Context, id uint64) (*do.AdminDO, error) {
	model, err := a.adminMysqlRepo.FindAdminByID(ctx, id)
	if err != nil {
		logger.Warn("[DOMAIN] 管理员查询失败", zap.Error(err), zap.Uint64("admin_id", id))
		return nil, common.AdminQueryErr.WithErr(err)
	}
	if model == nil {
		return nil, common.AdminNotFoundErr
	}
	return convert.AdminModelToDO(model), nil
}

// FindAdminsByIDs 批量取得管理员领域对象，缺失管理员不占位，结果不依赖仓储返回顺序。
func (a *AdminDomainService) FindAdminsByIDs(ctx context.Context, adminIDs []uint64) (map[uint64]*do.AdminDO, error) {
	admins := make(map[uint64]*do.AdminDO, len(adminIDs))
	if len(adminIDs) == 0 {
		return admins, nil
	}
	models, err := a.adminMysqlRepo.FindAdminsByIDs(ctx, adminIDs)
	if err != nil {
		logger.Warn("[DOMAIN] 批量查询管理员失败", zap.Error(err))
		return nil, common.AdminQueryErr.WithErr(err)
	}
	for _, model := range models {
		if model == nil || model.ID == 0 {
			continue
		}
		admin := convert.AdminModelToDO(model)
		admins[admin.ID] = admin
	}
	return admins, nil
}

// FindAdminByName 用户名查询
func (a *AdminDomainService) FindAdminByName(ctx context.Context, name string) (*do.AdminDO, error) {
	model, err := a.adminMysqlRepo.FindAdminByName(ctx, name)
	if err != nil {
		logger.Warn("[DOMAIN] 管理员查询失败", zap.Error(err), zap.String("admin_name", name))
		return nil, common.AdminQueryErr.WithErr(err)
	}
	if model == nil {
		return nil, common.AdminNotFoundErr
	}
	return convert.AdminModelToDO(model), nil
}

// ListAdmin 拒绝缺少操作者的旧列表入口。
func (a *AdminDomainService) ListAdmin(ctx context.Context, page, size int) ([]*do.AdminDO, int64, error) {
	return nil, 0, common.PermissionDeniedErr.WithMsg("查询管理员必须提供经过核验的操作者")
}

// ListManagedAdmins 先执行领域权限和分页校验，再查询管理列表。
func (a *AdminDomainService) ListManagedAdmins(ctx context.Context, operatorID uint64, page, size int) ([]*do.AdminDO, int64, error) {
	if err := a.RequirePermission(ctx, operatorID, "admins.read"); err != nil {
		return nil, 0, err
	}
	if page < 1 || size < 1 || size > 100 || page-1 > int(^uint(0)>>1)/size {
		return nil, 0, common.ParamErr.WithMsg("分页参数不合法")
	}
	list, total, err := a.adminMysqlRepo.ListAdmin(ctx, page, size)
	if err != nil {
		logger.Warn("[DOMAIN] 管理员列表查询失败", zap.Error(err))
		return nil, 0, common.AdminQueryErr
	}

	var res []*do.AdminDO
	for _, v := range list {
		if v != nil && !v.DeletedAt.Valid {
			res = append(res, convert.AdminModelToDO(v))
		}
	}
	return res, total, nil
}

// UpdateAdminStatus 超管启用/禁用指定管理员。
// operatorId 是操作者（来自鉴权态），adminID 是被操作对象；
// 权限不变量由 ensureCanManageAdmin 保证，Repo 侧 SQL 条件做并发兜底。
func (a *AdminDomainService) UpdateAdminStatus(ctx context.Context, operatorId uint64, adminID uint64, status int) error {
	_, err := a.UpdateManagedAdminStatus(ctx, operatorId, adminID, status)
	return err
}

// ResetAdminPWD 超管重置指定管理员的密码。
// operatorID 是操作者（来自鉴权态），adminID 是被重置对象；
// 权限不变量由 ensureCanManageAdmin 保证，Repo 侧 SQL 条件做并发兜底。
func (a *AdminDomainService) ResetAdminPWD(ctx context.Context, operatorID uint64, adminID uint64, newPwd string) error {
	return a.resetManagedPassword(ctx, operatorID, adminID, newPwd)
}

// ensureCanManageAdmin 保证启用的超管只能管理其他普通管理员，任何入口都必须遵守。
func (a *AdminDomainService) ensureCanManageAdmin(ctx context.Context, operatorID, targetID uint64, permission string) error {
	if operatorID == targetID {
		return common.PermissionDeniedErr.WithMsg("不能对自己执行该操作")
	}
	if err := a.RequirePermission(ctx, operatorID, permission); err != nil {
		return err
	}
	// 2. 目标：必须存在、且为普通管理员
	target, err := a.adminMysqlRepo.FindAdminByID(ctx, targetID)
	if err != nil {
		return common.AdminQueryErr.WithErr(err)
	}
	if target == nil || target.DeletedAt.Valid {
		return common.AdminNotFoundErr
	}

	if !do.AdminRoleAssignable(target.Role) || (target.Status != consts.AdminStatusEnabled && target.Status != consts.AdminStatusDisabled) {
		return common.PermissionDeniedErr.WithMsg("只能操作普通管理员")
	}

	return nil
}
