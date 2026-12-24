package do

import "time"

// AdminManagementChange 是经过领域校验的条件更新与审计输入，密码不进入审计。
type AdminManagementChange struct {
	OperatorID           uint64
	TargetID             uint64
	ExpectedRole         int
	ExpectedStatus       int
	ExpectedTokenVersion uint64
	Role                 *int
	Status               *int
	PasswordHash         *string
	Action               string
}

// AdminRoleAudit 保存可查询的账号权限操作记录，不保存凭据。
type AdminRoleAudit struct {
	ID           uint64    `json:"id"`
	OperatorID   uint64    `json:"operator_id"`
	TargetID     uint64    `json:"target_id"`
	Action       string    `json:"action"`
	BeforeRole   int       `json:"before_role"`
	AfterRole    int       `json:"after_role"`
	BeforeStatus int       `json:"before_status"`
	AfterStatus  int       `json:"after_status"`
	CreateAt     time.Time `json:"create_at"`
}
