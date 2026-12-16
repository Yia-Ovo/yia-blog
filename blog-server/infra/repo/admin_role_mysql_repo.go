package repo

import (
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type adminRoleMysqlRepo struct{ db *gorm.DB }

func NewAdminRoleMysqlRepo(db *gorm.DB) domainrepo.AdminRoleRepo { return &adminRoleMysqlRepo{db: db} }

func (r *adminRoleMysqlRepo) OwnerAdminID(ctx context.Context) (uint64, error) {
	var ownership model.SystemOwnershipModel
	err := r.db.WithContext(ctx).Where("id = ?", 1).Take(&ownership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	return ownership.OwnerAdminID, err
}

// lockOwner 按统一顺序锁归属和操作者，SQL再次约束实时所有者身份。
func lockAdminOwner(tx *gorm.DB, operatorID uint64) error {
	var ownership model.SystemOwnershipModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND owner_admin_id = ?", 1, operatorID).Take(&ownership).Error; err != nil {
		return err
	}
	var operator model.AdminModel
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND role = ? AND status = ?", operatorID, do.AdminRoleOwner, 1).Take(&operator).Error
}

func (r *adminRoleMysqlRepo) CreateManagedAdmin(ctx context.Context, operatorID uint64, admin *do.AdminDO) error {
	if admin == nil || !do.AdminRoleAssignable(admin.Role) || operatorID == 0 {
		return gorm.ErrInvalidData
	}
	var createdID uint64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAdminOwner(tx, operatorID); err != nil {
			return err
		}
		identity := model.AdminModel{AdminName: admin.AdminName, Password: admin.Password, Role: admin.Role, Status: 1, CreateAt: admin.CreateAt, UpdateAt: admin.UpdateAt}
		if err := tx.Create(&identity).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.AdminRoleAuditModel{OperatorID: operatorID, TargetID: identity.ID, Action: "admin.create", BeforeRole: -1, AfterRole: identity.Role, BeforeStatus: -1, AfterStatus: identity.Status, CreateAt: time.Now()}).Error; err != nil {
			return err
		}
		createdID = identity.ID
		return nil
	})
	if err == nil {
		admin.ID = createdID
	}
	return err
}

func (r *adminRoleMysqlRepo) ApplyAdminChange(ctx context.Context, change *do.AdminManagementChange) error {
	if change == nil || change.OperatorID == 0 || change.TargetID == 0 || change.OperatorID == change.TargetID || !do.AdminRoleAssignable(change.ExpectedRole) || (change.ExpectedStatus != 0 && change.ExpectedStatus != 1) {
		return gorm.ErrInvalidData
	}
	if change.Role != nil && !do.AdminRoleAssignable(*change.Role) {
		return gorm.ErrInvalidData
	}
	if change.Status != nil && *change.Status != 0 && *change.Status != 1 {
		return gorm.ErrInvalidData
	}
	if change.PasswordHash != nil && *change.PasswordHash == "" {
		return gorm.ErrInvalidData
	}
	switch change.Action {
	case "admin.role":
		if change.Role == nil || change.Status != nil || change.PasswordHash != nil {
			return gorm.ErrInvalidData
		}
	case "admin.status":
		if change.Status == nil || change.Role != nil || change.PasswordHash != nil {
			return gorm.ErrInvalidData
		}
	case "admin.password":
		if change.PasswordHash == nil || change.Role != nil || change.Status != nil {
			return gorm.ErrInvalidData
		}
	default:
		return gorm.ErrInvalidData
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAdminOwner(tx, change.OperatorID); err != nil {
			return err
		}
		values := map[string]interface{}{"token_version": gorm.Expr("token_version + ?", 1), "update_at": time.Now()}
		afterRole, afterStatus := change.ExpectedRole, change.ExpectedStatus
		if change.Role != nil {
			values["role"] = *change.Role
			afterRole = *change.Role
		}
		if change.Status != nil {
			values["status"] = *change.Status
			afterStatus = *change.Status
		}
		if change.PasswordHash != nil {
			values["password"] = *change.PasswordHash
		}
		result := tx.Model(&model.AdminModel{}).Where("id = ? AND role = ? AND status = ? AND token_version = ?", change.TargetID, change.ExpectedRole, change.ExpectedStatus, change.ExpectedTokenVersion).Updates(values)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return domainrepo.ErrNoRowsAffected
		}
		return tx.Create(&model.AdminRoleAuditModel{OperatorID: change.OperatorID, TargetID: change.TargetID, Action: change.Action, BeforeRole: change.ExpectedRole, AfterRole: afterRole, BeforeStatus: change.ExpectedStatus, AfterStatus: afterStatus, CreateAt: time.Now()}).Error
	})
}

func (r *adminRoleMysqlRepo) ListAdminRoleAudits(ctx context.Context, page, pageSize int) ([]*do.AdminRoleAudit, int64, error) {
	var total int64
	var rows []*model.AdminRoleAuditModel
	query := r.db.WithContext(ctx).Model(&model.AdminRoleAuditModel{})
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	result := make([]*do.AdminRoleAudit, 0, len(rows))
	for _, row := range rows {
		result = append(result, &do.AdminRoleAudit{ID: row.ID, OperatorID: row.OperatorID, TargetID: row.TargetID, Action: row.Action, BeforeRole: row.BeforeRole, AfterRole: row.AfterRole, BeforeStatus: row.BeforeStatus, AfterStatus: row.AfterStatus, CreateAt: row.CreateAt})
	}
	return result, total, nil
}
