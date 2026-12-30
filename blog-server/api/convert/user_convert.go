package convert

import (
	"blog-server/api/dto"
	appcommand "blog-server/app/command"
	appresult "blog-server/app/result"
)

// PublicUserInfoResultToDTO 在API边界投影结果，保留nil和集合语义。
func PublicUserInfoResultToDTO(value *appresult.PublicUserInfoResult) *dto.PublicUserInfo {
	if value == nil {
		return nil
	}
	return &dto.PublicUserInfo{
		ID:        value.ID,
		NickName:  value.NickName,
		Avatar:    value.Avatar,
		Signature: value.Signature,
	}
}

// PublicUserInfoResultListToDTO 在API边界投影结果，保留nil和集合语义。
func PublicUserInfoResultListToDTO(values []appresult.PublicUserInfoResult) []dto.PublicUserInfo {
	if values == nil {
		return nil
	}
	output := make([]dto.PublicUserInfo, len(values))
	for index := range values {
		output[index] = *PublicUserInfoResultToDTO(&values[index])
	}
	return output
}

// UserBaseResultToDTO 在API边界投影结果，保留nil和集合语义。
func UserBaseResultToDTO(value *appresult.UserBaseResult) *dto.UserBaseDTO {
	if value == nil {
		return nil
	}
	return &dto.UserBaseDTO{
		ID:           value.ID,
		NickName:     value.NickName,
		Avatar:       value.Avatar,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		Gender:       value.Gender,
		Signature:    value.Signature,
		Email:        value.Email,
	}
}

// UserBaseResultListToDTO 在API边界投影结果，保留nil和集合语义。
func UserBaseResultListToDTO(values []appresult.UserBaseResult) []dto.UserBaseDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.UserBaseDTO, len(values))
	for index := range values {
		output[index] = *UserBaseResultToDTO(&values[index])
	}
	return output
}

// UserInfoResultToDTO 在API边界投影结果，保留nil和集合语义。
func UserInfoResultToDTO(value *appresult.UserInfoResult) *dto.UserInfoData {
	if value == nil {
		return nil
	}
	return &dto.UserInfoData{
		UserBaseDTO: *UserBaseResultToDTO(&value.UserBaseResult),
		LastLoginAt: value.LastLoginAt,
		CreateAt:    value.CreateAt,
		UpdateAt:    value.UpdateAt,
	}
}

// UserInfoResultListToDTO 在API边界投影结果，保留nil和集合语义。
func UserInfoResultListToDTO(values []appresult.UserInfoResult) []dto.UserInfoData {
	if values == nil {
		return nil
	}
	output := make([]dto.UserInfoData, len(values))
	for index := range values {
		output[index] = *UserInfoResultToDTO(&values[index])
	}
	return output
}

// UserLoginResultToDTO 在API边界投影结果，保留nil和集合语义。
func UserLoginResultToDTO(value *appresult.UserLoginResult) *dto.LoginResp {
	if value == nil {
		return nil
	}
	return &dto.LoginResp{
		Token:  value.Token,
		Expire: value.Expire,
		Data:   *UserBaseResultToDTO(&value.Data),
	}
}

// UserLoginResultListToDTO 在API边界投影结果，保留nil和集合语义。
func UserLoginResultListToDTO(values []appresult.UserLoginResult) []dto.LoginResp {
	if values == nil {
		return nil
	}
	output := make([]dto.LoginResp, len(values))
	for index := range values {
		output[index] = *UserLoginResultToDTO(&values[index])
	}
	return output
}

// UserRegisterCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UserRegisterCommandFromDTO(value *dto.UserRegisterReq) *appcommand.UserRegisterCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UserRegisterCommand{
		NickName: value.NickName,
		Password: value.Password,
	}
}

// UserLoginCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UserLoginCommandFromDTO(value *dto.UserLoginReq) *appcommand.UserLoginCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UserLoginCommand{
		NickName: value.NickName,
		Password: value.Password,
	}
}

// UserUpdatePasswordCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UserUpdatePasswordCommandFromDTO(value *dto.UserUpdatePWDReq) *appcommand.UserUpdatePasswordCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UserUpdatePasswordCommand{
		OldPassword: value.OldPassword,
		NewPassword: value.NewPassword,
	}
}

// UserUpdateInfoCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UserUpdateInfoCommandFromDTO(value *dto.UserUpdateInfoReq) *appcommand.UserUpdateInfoCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UserUpdateInfoCommand{
		NickName:  value.NickName,
		Avatar:    value.Avatar,
		Gender:    value.Gender,
		Signature: value.Signature,
		Email:     value.Email,
	}
}

// UserFindInfoCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UserFindInfoCommandFromDTO(value *dto.UserFindInfoReq) *appcommand.UserFindInfoCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UserFindInfoCommand{
		NickName: value.NickName,
	}
}
