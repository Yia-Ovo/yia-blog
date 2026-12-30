package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
)

// CommentModelToDO 把持久化字段完整映射到领域对象；nil 输入仍为 nil。
func CommentModelToDO(value *model.CommentModel) *do.CommentDO {
	if value == nil {
		return nil
	}
	result := &do.CommentDO{
		ID:        value.ID,
		UserID:    value.UserID,
		ArticleID: value.ArticleID,
		ParentID:  value.ParentID,
		AdminID:   value.AdminID,
		Nickname:  value.Nickname,
		Email:     value.Email,
		Avatar:    value.Avatar,
		Content:   value.Content,
		IP:        value.IP,
		UserAgent: value.UserAgent,
		Status:    value.Status,
		Likes:     value.Likes,
		CreateAt:  value.CreateAt,
		UpdateAt:  value.UpdateAt,
		DeletedAt: do.NullableTime{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}
	return result
}

// CommentDOToModel 仅由仓储边界使用，保持旧 SQL / Redis Model 编码。
func CommentDOToModel(value *do.CommentDO) *model.CommentModel {
	if value == nil {
		return nil
	}
	result := &model.CommentModel{
		ID:        value.ID,
		UserID:    value.UserID,
		ArticleID: value.ArticleID,
		ParentID:  value.ParentID,
		AdminID:   value.AdminID,
		Nickname:  value.Nickname,
		Email:     value.Email,
		Avatar:    value.Avatar,
		Content:   value.Content,
		IP:        value.IP,
		UserAgent: value.UserAgent,
		Status:    value.Status,
		Likes:     value.Likes,
		CreateAt:  value.CreateAt,
		UpdateAt:  value.UpdateAt,
		DeletedAt: gorm.DeletedAt{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}
	return result
}

func CommentModelsToDOs(values []*model.CommentModel) []*do.CommentDO {
	if values == nil {
		return nil
	}
	result := make([]*do.CommentDO, len(values))
	for i := range values {
		result[i] = CommentModelToDO(values[i])
	}
	return result
}

func CommentModelValuesToDOs(values []model.CommentModel) []do.CommentDO {
	if values == nil {
		return nil
	}
	result := make([]do.CommentDO, len(values))
	for i := range values {
		result[i] = *CommentModelToDO(&values[i])
	}
	return result
}

func CommentDOValuesToModels(values []do.CommentDO) []model.CommentModel {
	if values == nil {
		return nil
	}
	result := make([]model.CommentModel, len(values))
	for i := range values {
		result[i] = *CommentDOToModel(&values[i])
	}
	return result
}
