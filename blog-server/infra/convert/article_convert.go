package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
)

// ArticleModelToDO 把持久化字段完整映射到领域对象；nil 输入仍为 nil。
func ArticleModelToDO(value *model.ArticleModel) *do.ArticleDO {
	if value == nil {
		return nil
	}
	result := &do.ArticleDO{
		ID:            value.ID,
		UserID:        value.UserID,
		AdminID:       value.AdminID,
		Title:         value.Title,
		Cover:         value.Cover,
		Summary:       value.Summary,
		Content:       value.Content,
		CategoryID:    value.CategoryID,
		TagIDs:        value.TagIDs,
		Status:        value.Status,
		Sort:          value.Sort,
		Views:         value.Views,
		Likes:         value.Likes,
		Comments:      value.Comments,
		IsTop:         value.IsTop,
		CommentStatus: value.CommentStatus,
		PublishAt:     value.PublishAt,
		CreateAt:      value.CreateAt,
		UpdateAt:      value.UpdateAt,
		DeletedAt:     do.NullableTime{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}

	if value.CommentContext != nil {
		result.CommentContext = make([]do.CommentDO, len(value.CommentContext))
		for i := range value.CommentContext {
			result.CommentContext[i] = *CommentModelToDO(&value.CommentContext[i])
		}
	}
	return result
}

// ArticleDOToModel 仅由仓储边界使用，保持旧 SQL / Redis Model 编码。
func ArticleDOToModel(value *do.ArticleDO) *model.ArticleModel {
	if value == nil {
		return nil
	}
	result := &model.ArticleModel{
		ID:            value.ID,
		UserID:        value.UserID,
		AdminID:       value.AdminID,
		Title:         value.Title,
		Cover:         value.Cover,
		Summary:       value.Summary,
		Content:       value.Content,
		CategoryID:    value.CategoryID,
		TagIDs:        value.TagIDs,
		Status:        value.Status,
		Sort:          value.Sort,
		Views:         value.Views,
		Likes:         value.Likes,
		Comments:      value.Comments,
		IsTop:         value.IsTop,
		CommentStatus: value.CommentStatus,
		PublishAt:     value.PublishAt,
		CreateAt:      value.CreateAt,
		UpdateAt:      value.UpdateAt,
		DeletedAt:     gorm.DeletedAt{Time: value.DeletedAt.Time, Valid: value.DeletedAt.Valid},
	}

	if value.CommentContext != nil {
		result.CommentContext = make([]model.CommentModel, len(value.CommentContext))
		for i := range value.CommentContext {
			result.CommentContext[i] = *CommentDOToModel(&value.CommentContext[i])
		}
	}
	return result
}

func ArticleModelsToDOs(values []*model.ArticleModel) []*do.ArticleDO {
	if values == nil {
		return nil
	}
	result := make([]*do.ArticleDO, len(values))
	for i := range values {
		result[i] = ArticleModelToDO(values[i])
	}
	return result
}

func ArticleModelValuesToDOs(values []model.ArticleModel) []do.ArticleDO {
	if values == nil {
		return nil
	}
	result := make([]do.ArticleDO, len(values))
	for i := range values {
		result[i] = *ArticleModelToDO(&values[i])
	}
	return result
}

func ArticleDOValuesToModels(values []do.ArticleDO) []model.ArticleModel {
	if values == nil {
		return nil
	}
	result := make([]model.ArticleModel, len(values))
	for i := range values {
		result[i] = *ArticleDOToModel(&values[i])
	}
	return result
}
