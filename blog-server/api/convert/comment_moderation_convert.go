package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// ManagedCommentResultToDTO 在API边界投影结果，保留nil和集合语义。
func ManagedCommentResultToDTO(value *appresult.ManagedCommentResult) *dto.ManagedComment {
	if value == nil {
		return nil
	}
	return &dto.ManagedComment{
		ID:        value.ID,
		ArticleID: value.ArticleID,
		ParentID:  value.ParentID,
		Nickname:  value.Nickname,
		Avatar:    value.Avatar,
		Content:   value.Content,
		Status:    value.Status,
		Likes:     value.Likes,
		CreateAt:  value.CreateAt,
		UpdateAt:  value.UpdateAt,
	}
}

// ManagedCommentResultListToDTO 在API边界投影结果，保留nil和集合语义。
func ManagedCommentResultListToDTO(values []appresult.ManagedCommentResult) []dto.ManagedComment {
	if values == nil {
		return nil
	}
	output := make([]dto.ManagedComment, len(values))
	for index := range values {
		output[index] = *ManagedCommentResultToDTO(&values[index])
	}
	return output
}
