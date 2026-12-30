package convert

import (
	"blog-server/api/dto"
	appcommand "blog-server/app/command"
	appresult "blog-server/app/result"
)

// AdminBaseResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminBaseResultToDTO(value *appresult.AdminBaseResult) *dto.AdminBaseDTO {
	if value == nil {
		return nil
	}
	return &dto.AdminBaseDTO{
		ID:           value.ID,
		AdminName:    value.AdminName,
		Avatar:       value.Avatar,
		Role:         value.Role,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		Email:        value.Email,
		Remark:       value.Remark,
		Permissions:  value.Permissions,
		ArticleScope: value.ArticleScope,
		IsOwner:      value.IsOwner,
	}
}

// AdminBaseResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminBaseResultListToDTO(values []appresult.AdminBaseResult) []dto.AdminBaseDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminBaseDTO, len(values))
	for index := range values {
		output[index] = *AdminBaseResultToDTO(&values[index])
	}
	return output
}

// AdminInfoResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminInfoResultToDTO(value *appresult.AdminInfoResult) *dto.AdminInfoData {
	if value == nil {
		return nil
	}
	return &dto.AdminInfoData{
		AdminBaseDTO: *AdminBaseResultToDTO(&value.AdminBaseResult),
		LastLoginAt:  value.LastLoginAt,
		CreateAt:     value.CreateAt,
		UpdateAt:     value.UpdateAt,
	}
}

// AdminInfoResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminInfoResultListToDTO(values []appresult.AdminInfoResult) []dto.AdminInfoData {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminInfoData, len(values))
	for index := range values {
		output[index] = *AdminInfoResultToDTO(&values[index])
	}
	return output
}

// AdminLoginResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminLoginResultToDTO(value *appresult.AdminLoginResult) *dto.AdminLoginResp {
	if value == nil {
		return nil
	}
	return &dto.AdminLoginResp{
		Token:  value.Token,
		Expire: value.Expire,
		Data:   *AdminBaseResultToDTO(&value.Data),
	}
}

// AdminLoginResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminLoginResultListToDTO(values []appresult.AdminLoginResult) []dto.AdminLoginResp {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminLoginResp, len(values))
	for index := range values {
		output[index] = *AdminLoginResultToDTO(&values[index])
	}
	return output
}

// AdminListResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminListResultToDTO(value *appresult.AdminListResult) *dto.AdminListResp {
	if value == nil {
		return nil
	}
	return &dto.AdminListResp{
		List:     AdminInfoResultListToDTO(value.List),
		Total:    value.Total,
		Page:     value.Page,
		PageSize: value.PageSize,
	}
}

// AdminListResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminListResultListToDTO(values []appresult.AdminListResult) []dto.AdminListResp {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminListResp, len(values))
	for index := range values {
		output[index] = *AdminListResultToDTO(&values[index])
	}
	return output
}

// AdminRoleAuditResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminRoleAuditResultToDTO(value *appresult.AdminRoleAuditResult) *dto.AdminRoleAuditData {
	if value == nil {
		return nil
	}
	return &dto.AdminRoleAuditData{
		ID:           value.ID,
		OperatorID:   value.OperatorID,
		TargetID:     value.TargetID,
		Action:       value.Action,
		BeforeRole:   value.BeforeRole,
		AfterRole:    value.AfterRole,
		BeforeStatus: value.BeforeStatus,
		AfterStatus:  value.AfterStatus,
		CreateAt:     value.CreateAt,
	}
}

// AdminRoleAuditResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminRoleAuditResultListToDTO(values []appresult.AdminRoleAuditResult) []dto.AdminRoleAuditData {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminRoleAuditData, len(values))
	for index := range values {
		output[index] = *AdminRoleAuditResultToDTO(&values[index])
	}
	return output
}

// AdminRoleAuditListResultToDTO 在API边界投影结果，保留nil和集合语义。
func AdminRoleAuditListResultToDTO(value *appresult.AdminRoleAuditListResult) *dto.AdminRoleAuditListResp {
	if value == nil {
		return nil
	}
	return &dto.AdminRoleAuditListResp{
		List:     AdminRoleAuditResultListToDTO(value.List),
		Total:    value.Total,
		Page:     value.Page,
		PageSize: value.PageSize,
	}
}

// AdminRoleAuditListResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AdminRoleAuditListResultListToDTO(values []appresult.AdminRoleAuditListResult) []dto.AdminRoleAuditListResp {
	if values == nil {
		return nil
	}
	output := make([]dto.AdminRoleAuditListResp, len(values))
	for index := range values {
		output[index] = *AdminRoleAuditListResultToDTO(&values[index])
	}
	return output
}

// AdminCreateCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminCreateCommandFromDTO(value *dto.AdminCreateReq) *appcommand.AdminCreateCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminCreateCommand{
		AdminName: value.AdminName,
		Password:  value.Password,
		Role:      value.Role,
	}
}

// AdminLoginCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminLoginCommandFromDTO(value *dto.AdminLoginReq) *appcommand.AdminLoginCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminLoginCommand{
		AdminName: value.AdminName,
		Password:  value.Password,
	}
}

// AdminUpdatePasswordCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminUpdatePasswordCommandFromDTO(value *dto.AdminUpdatePWDReq) *appcommand.AdminUpdatePasswordCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminUpdatePasswordCommand{
		OldPassword: value.OldPassword,
		NewPassword: value.NewPassword,
	}
}

// AdminUpdateInfoCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminUpdateInfoCommandFromDTO(value *dto.AdminUpdateInfoReq) *appcommand.AdminUpdateInfoCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminUpdateInfoCommand{
		AdminName: value.AdminName,
		Avatar:    value.Avatar,
		Email:     value.Email,
		Remark:    value.Remark,
	}
}

// AdminUpdateRoleCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminUpdateRoleCommandFromDTO(value *dto.AdminUpdateRoleReq) *appcommand.AdminUpdateRoleCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminUpdateRoleCommand{
		ID:   value.ID,
		Role: value.Role,
	}
}

// AdminFindInfoCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminFindInfoCommandFromDTO(value *dto.AdminFindInfoReq) *appcommand.AdminFindInfoCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminFindInfoCommand{
		AdminName: value.AdminName,
	}
}

// AdminListCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func AdminListCommandFromDTO(value *dto.AdminListReq) *appcommand.AdminListCommand {
	if value == nil {
		return nil
	}
	return &appcommand.AdminListCommand{
		Page:     value.Page,
		PageSize: value.PageSize,
	}
}
