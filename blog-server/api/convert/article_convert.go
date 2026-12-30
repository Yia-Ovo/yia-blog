package convert

import (
	"blog-server/api/dto"
	appcommand "blog-server/app/command"
	appresult "blog-server/app/result"
)

// AuthorInfoResultToDTO 在API边界投影结果，保留nil和集合语义。
func AuthorInfoResultToDTO(value *appresult.AuthorInfoResult) *dto.AuthorInfo {
	if value == nil {
		return nil
	}
	return &dto.AuthorInfo{
		Type:      value.Type,
		Name:      value.Name,
		Avatar:    value.Avatar,
		Signature: value.Signature,
	}
}

// AuthorInfoResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AuthorInfoResultListToDTO(values []appresult.AuthorInfoResult) []dto.AuthorInfo {
	if values == nil {
		return nil
	}
	output := make([]dto.AuthorInfo, len(values))
	for index := range values {
		output[index] = *AuthorInfoResultToDTO(&values[index])
	}
	return output
}

// CreateArticleCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func CreateArticleCommandFromDTO(value *dto.CreateArticleReq) *appcommand.CreateArticleCommand {
	if value == nil {
		return nil
	}
	return &appcommand.CreateArticleCommand{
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
	}
}

// UpdateArticleCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func UpdateArticleCommandFromDTO(value *dto.UpdateArticleReq) *appcommand.UpdateArticleCommand {
	if value == nil {
		return nil
	}
	return &appcommand.UpdateArticleCommand{
		ID:            value.ID,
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
	}
}

// ArticlePageCommandFromDTO 从HTTP契约构造独立用例输入，保留缺失与显式零值。
func ArticlePageCommandFromDTO(value *dto.ArticlePageQuery) *appcommand.ArticlePageCommand {
	if value == nil {
		return nil
	}
	return &appcommand.ArticlePageCommand{
		ExcludeIDs: value.ExcludeIDs,
		PageNum:    value.PageNum,
		PageSize:   value.PageSize,
		Title:      value.Title,
		CategoryID: value.CategoryID,
		Status:     value.Status,
		IsTop:      value.IsTop,
	}
}
