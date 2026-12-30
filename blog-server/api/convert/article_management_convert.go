package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// ManagedArticleResultToDTO 在API边界投影结果，保留nil和集合语义。
func ManagedArticleResultToDTO(value *appresult.ManagedArticleResult) *dto.ManagedArticle {
	if value == nil {
		return nil
	}
	return &dto.ManagedArticle{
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
		IsTop:         value.IsTop,
		CommentStatus: value.CommentStatus,
		PublishAt:     value.PublishAt,
		CreateAt:      value.CreateAt,
		UpdateAt:      value.UpdateAt,
	}
}

// ManagedArticleResultListToDTO 在API边界投影结果，保留nil和集合语义。
func ManagedArticleResultListToDTO(values []appresult.ManagedArticleResult) []dto.ManagedArticle {
	if values == nil {
		return nil
	}
	output := make([]dto.ManagedArticle, len(values))
	for index := range values {
		output[index] = *ManagedArticleResultToDTO(&values[index])
	}
	return output
}
