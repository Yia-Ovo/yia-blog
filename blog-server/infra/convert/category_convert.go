package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
	"time"
)

// CategoryModelToDO 把持久化字段完整映射到领域对象；nil 输入仍为 nil。
func CategoryModelToDO(value *model.CategoryModel) *do.CategoryDO {
	if value == nil {
		return nil
	}
	result := &do.CategoryDO{
		ID:        value.ID,
		Name:      value.Name,
		Sort:      value.Sort,
		Status:    value.Status,
		CreateAt:  value.CreateAt,
		UpdateAt:  value.UpdateAt,
		DeletedAt: do.NullableTime{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
		IsDeleted: value.DeletedAt.Valid,
	}
	return result
}

// CategoryDOToModel 仅由仓储边界使用，保持旧 SQL / Redis Model 编码。
func CategoryDOToModel(value *do.CategoryDO) *model.CategoryModel {
	if value == nil {
		return nil
	}
	result := &model.CategoryModel{
		ID:        value.ID,
		Name:      value.Name,
		Sort:      value.Sort,
		Status:    value.Status,
		CreateAt:  value.CreateAt,
		UpdateAt:  value.UpdateAt,
		DeletedAt: gorm.DeletedAt{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}

	// 兼容旧调用只设置 IsDeleted 的分类对象；读取所得 DO 始终保留准确删除时间。
	if !result.DeletedAt.Valid && value.IsDeleted {
		result.DeletedAt = gorm.DeletedAt{Time: time.Now(), Valid: true}
	}
	return result
}

func CategoryModelsToDOs(values []*model.CategoryModel) []*do.CategoryDO {
	if values == nil {
		return nil
	}
	result := make([]*do.CategoryDO, len(values))
	for i := range values {
		result[i] = CategoryModelToDO(values[i])
	}
	return result
}

func CategoryModelValuesToDOs(values []model.CategoryModel) []do.CategoryDO {
	if values == nil {
		return nil
	}
	result := make([]do.CategoryDO, len(values))
	for i := range values {
		result[i] = *CategoryModelToDO(&values[i])
	}
	return result
}

func CategoryDOValuesToModels(values []do.CategoryDO) []model.CategoryModel {
	if values == nil {
		return nil
	}
	result := make([]model.CategoryModel, len(values))
	for i := range values {
		result[i] = *CategoryDOToModel(&values[i])
	}
	return result
}
