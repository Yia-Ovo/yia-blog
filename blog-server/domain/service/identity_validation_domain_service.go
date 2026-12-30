package service

import (
	"blog-server/common"
	"blog-server/common/utils/password"
	"regexp"
)

// ValidatePasswordChange 复用既有密码规则，注册时 oldPassword 为空。
// 此方法不读写仓储，App 可以在原反馈位置调用，Domain 写入口也必须执行。
func (u *UserDomainService) ValidatePasswordChange(oldPassword, newPassword string) error {
	return identityPasswordValidation(oldPassword, newPassword)
}

// ValidatePasswordChange 校验管理员改密，复用既有密码规则且不访问仓储。
func (a *AdminDomainService) ValidatePasswordChange(oldPassword, newPassword string) error {
	return identityPasswordValidation(oldPassword, newPassword)
}

func identityPasswordValidation(oldPassword, newPassword string) error {
	if message := password.CheckPasswordFormat(oldPassword, newPassword); message != "" {
		return common.UserNewPasswordInvalidErr.WithMsg(message)
	}
	return nil
}

var adminEmailPattern = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

// ValidateEmailUpdate 保留原 App 邮箱规则，nil 不更新，空串明确清空。
func (a *AdminDomainService) ValidateEmailUpdate(email *string) error {
	if email != nil && *email != "" && !adminEmailPattern.MatchString(*email) {
		return common.ParamErr.WithMsg("邮箱格式不正确")
	}
	return nil
}
