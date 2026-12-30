package command

// AdminCreateCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminCreateCommand struct {
	AdminName string
	Password  string
	Role      *int // 只创建普通管理员，不开放系统所有者角色分配
}

// AdminLoginCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminLoginCommand struct {
	AdminName string
	Password  string
}

// AdminUpdatePasswordCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminUpdatePasswordCommand struct {
	OldPassword string
	NewPassword string
}

// AdminUpdateInfoCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminUpdateInfoCommand struct {
	AdminName *string
	Avatar    *string
	Email     *string
	Remark    *string
}

// AdminUpdateRoleCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminUpdateRoleCommand struct {
	ID   uint64
	Role *int
}

// AdminFindInfoCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminFindInfoCommand struct {
	AdminName string
}

// AdminListCommand 是独立用例输入；HTTP绑定由API层完成。
type AdminListCommand struct {
	Page     int
	PageSize int
}
