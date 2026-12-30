package command

// UserRegisterCommand 是独立用例输入；HTTP绑定由API层完成。
type UserRegisterCommand struct {
	NickName string
	Password string
}

// UserLoginCommand 是独立用例输入；HTTP绑定由API层完成。
type UserLoginCommand struct {
	NickName string
	Password string
}

// UserUpdatePasswordCommand 是独立用例输入；HTTP绑定由API层完成。
type UserUpdatePasswordCommand struct {
	OldPassword string
	NewPassword string
}

// UserUpdateInfoCommand 是独立用例输入；HTTP绑定由API层完成。
type UserUpdateInfoCommand struct {
	NickName  *string
	Avatar    *string
	Gender    *int
	Signature *string
	Email     *string
}

// UserFindInfoCommand 是独立用例输入；HTTP绑定由API层完成。
type UserFindInfoCommand struct {
	NickName string
}
