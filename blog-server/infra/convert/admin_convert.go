package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
)

// AdminModelToDO 把持久化字段完整映射到领域对象；nil 输入仍为 nil。
func AdminModelToDO(value *model.AdminModel) *do.AdminDO {
	if value == nil {
		return nil
	}
	result := &do.AdminDO{
		ID:           value.ID,
		AdminName:    value.AdminName,
		Password:     value.Password,
		Avatar:       value.Avatar,
		Role:         value.Role,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		LastLoginAt:  value.LastLoginAt,
		CreateAt:     value.CreateAt,
		UpdateAt:     value.UpdateAt,
		Email:        value.Email,
		Remark:       value.Remark,
		DeletedAt:    do.NullableTime{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}
	return result
}

// AdminDOToModel 仅由仓储边界使用，保持旧 SQL / Redis Model 编码。
func AdminDOToModel(value *do.AdminDO) *model.AdminModel {
	if value == nil {
		return nil
	}
	result := &model.AdminModel{
		ID:           value.ID,
		AdminName:    value.AdminName,
		Password:     value.Password,
		Avatar:       value.Avatar,
		Role:         value.Role,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		LastLoginAt:  value.LastLoginAt,
		CreateAt:     value.CreateAt,
		UpdateAt:     value.UpdateAt,
		Email:        value.Email,
		Remark:       value.Remark,
		DeletedAt:    gorm.DeletedAt{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}
	return result
}

func AdminModelsToDOs(values []*model.AdminModel) []*do.AdminDO {
	if values == nil {
		return nil
	}
	result := make([]*do.AdminDO, len(values))
	for i := range values {
		result[i] = AdminModelToDO(values[i])
	}
	return result
}

func AdminModelValuesToDOs(values []model.AdminModel) []do.AdminDO {
	if values == nil {
		return nil
	}
	result := make([]do.AdminDO, len(values))
	for i := range values {
		result[i] = *AdminModelToDO(&values[i])
	}
	return result
}

func AdminDOValuesToModels(values []do.AdminDO) []model.AdminModel {
	if values == nil {
		return nil
	}
	result := make([]model.AdminModel, len(values))
	for i := range values {
		result[i] = *AdminDOToModel(&values[i])
	}
	return result
}
