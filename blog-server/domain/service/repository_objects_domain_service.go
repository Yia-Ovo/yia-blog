package service

import "blog-server/domain/do"

// 列表投影保持历史转换的空列表和 nil 元素契约，不依赖持久化模型。
func domainArticleValues(values []*do.ArticleDO) []do.ArticleDO {
	result := make([]do.ArticleDO, 0, len(values))
	for _, value := range values {
		if value != nil {
			result = append(result, *value)
		}
	}
	return result
}

func domainCategoryValues(values []*do.CategoryDO) []do.CategoryDO {
	result := make([]do.CategoryDO, 0, len(values))
	for _, value := range values {
		if value != nil && value.ID != 0 {
			result = append(result, *value)
		}
	}
	return result
}

func domainCommentValues(values []*do.CommentDO) []do.CommentDO {
	result := make([]do.CommentDO, 0, len(values))
	for _, value := range values {
		result = append(result, *value)
	}
	return result
}
