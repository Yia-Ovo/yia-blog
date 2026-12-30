package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
)

// UserModelToDO 把持久化字段完整映射到领域对象；nil 输入仍为 nil。
func UserModelToDO(value *model.UserModel) *do.UserDO {
	if value == nil {
		return nil
	}
	result := &do.UserDO{
		ID:           value.ID,
		NickName:     value.NickName,
		Password:     value.Password,
		Avatar:       value.Avatar,
		Gender:       value.Gender,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		LastLoginAt:  value.LastLoginAt,
		CreateAt:     value.CreateAt,
		UpdateAt:     value.UpdateAt,
		Signature:    value.Signature,
		Email:        value.Email,
		DeletedAt:    do.NullableTime{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
		IsDeleted:    value.DeletedAt.Valid,
	}
	return result
}

// UserDOToModel 仅由仓储边界使用，保持旧 SQL / Redis Model 编码。
func UserDOToModel(value *do.UserDO) *model.UserModel {
	if value == nil {
		return nil
	}
	result := &model.UserModel{
		ID:           value.ID,
		NickName:     value.NickName,
		Password:     value.Password,
		Avatar:       value.Avatar,
		Gender:       value.Gender,
		Status:       value.Status,
		TokenVersion: value.TokenVersion,
		LastLoginAt:  value.LastLoginAt,
		CreateAt:     value.CreateAt,
		UpdateAt:     value.UpdateAt,
		Signature:    value.Signature,
		Email:        value.Email,
		DeletedAt:    gorm.DeletedAt{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}
	return result
}

func UserModelsToDOs(values []*model.UserModel) []*do.UserDO {
	if values == nil {
		return nil
	}
	result := make([]*do.UserDO, len(values))
	for i := range values {
		result[i] = UserModelToDO(values[i])
	}
	return result
}

func UserModelValuesToDOs(values []model.UserModel) []do.UserDO {
	if values == nil {
		return nil
	}
	result := make([]do.UserDO, len(values))
	for i := range values {
		result[i] = *UserModelToDO(&values[i])
	}
	return result
}

func UserDOValuesToModels(values []do.UserDO) []model.UserModel {
	if values == nil {
		return nil
	}
	result := make([]model.UserModel, len(values))
	for i := range values {
		result[i] = *UserDOToModel(&values[i])
	}
	return result
}
