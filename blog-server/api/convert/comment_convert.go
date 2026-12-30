package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// CommentResultToDTO 在API边界投影结果，保留nil和集合语义。
func CommentResultToDTO(value *appresult.CommentResult) *dto.CommentVO {
	if value == nil {
		return nil
	}
	return &dto.CommentVO{
		ID:        value.ID,
		ArticleID: value.ArticleID,
		ParentID:  value.ParentID,
		Nickname:  value.Nickname,
		Avatar:    value.Avatar,
		Content:   value.Content,
		Likes:     value.Likes,
		CreateAt:  value.CreateAt,
	}
}

// CommentResultListToDTO 在API边界投影结果，保留nil和集合语义。
func CommentResultListToDTO(values []appresult.CommentResult) []dto.CommentVO {
	if values == nil {
		return nil
	}
	output := make([]dto.CommentVO, len(values))
	for index := range values {
		output[index] = *CommentResultToDTO(&values[index])
	}
	return output
}
