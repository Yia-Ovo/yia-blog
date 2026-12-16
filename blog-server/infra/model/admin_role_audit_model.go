package model

import "time"

// SystemOwnershipModel 的唯一主键固定为1，不开放日常修改接口。
type SystemOwnershipModel struct {
	ID           uint64 `gorm:"column:id;primaryKey"`
	OwnerAdminID uint64 `gorm:"column:owner_admin_id"`
}

func (SystemOwnershipModel) TableName() string { return "system_ownership" }

// AdminRoleAuditModel 与账号变更在同一事务中插入。
type AdminRoleAuditModel struct {
	ID           uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	OperatorID   uint64    `gorm:"column:operator_id"`
	TargetID     uint64    `gorm:"column:target_id"`
	Action       string    `gorm:"column:action"`
	BeforeRole   int       `gorm:"column:before_role"`
	AfterRole    int       `gorm:"column:after_role"`
	BeforeStatus int       `gorm:"column:before_status"`
	AfterStatus  int       `gorm:"column:after_status"`
	CreateAt     time.Time `gorm:"column:create_at"`
}

func (AdminRoleAuditModel) TableName() string { return "admin_role_audit" }
