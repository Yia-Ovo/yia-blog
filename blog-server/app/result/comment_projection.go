package result

import (
	"blog-server/domain/do"
)

// CommentFromDO 投影领域资料为独立用例结果。
func CommentFromDO(d *do.CommentDO) *CommentResult {
	if d == nil {
		return nil
	}
	return &CommentResult{
		ID:        d.ID,
		ArticleID: d.ArticleID,
		ParentID:  d.ParentID,
		Nickname:  d.Nickname,
		Avatar:    d.Avatar,
		Content:   d.Content,
		Likes:     d.Likes,
		CreateAt:  d.CreateAt,
	}
}

// CommentListFromDO 投影领域资料为独立用例结果。
func CommentListFromDO(list []do.CommentDO) []CommentResult {
	res := make([]CommentResult, 0, len(list))
	for i := range list {
		res = append(res, *CommentFromDO(&list[i]))
	}
	return res
}
