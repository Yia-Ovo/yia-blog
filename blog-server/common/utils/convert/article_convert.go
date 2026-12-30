// convert/article_convert.go
package convert

import (
	"blog-server/domain/do"
	infraConvert "blog-server/infra/convert"
	"blog-server/infra/model"
)

// ArticleModelToDO Model转DO
func ArticleModelToDO(m *model.ArticleModel) *do.ArticleDO {
	return infraConvert.ArticleModelToDO(m)
}

// ArticleDOToModel DO转Model
func ArticleDOToModel(d *do.ArticleDO) *model.ArticleModel {
	return infraConvert.ArticleDOToModel(d)
}

// ArticleModelListToDOList 模型列表转DO列表。
// ArticleModelToDO 对 nil 元素返回 nil，此处跳过而非解引用，避免 panic。
func ArticleModelListToDOList(list []*model.ArticleModel) []do.ArticleDO {
	res := make([]do.ArticleDO, 0, len(list))
	for _, v := range list {
		d := ArticleModelToDO(v)
		if d == nil {
			continue
		}
		res = append(res, *d)
	}
	return res
}

// ArticleDOListToModelList DO列表转模型列表
func ArticleDOListToModelList(list *[]do.ArticleDO) []*model.ArticleModel {
	res := make([]*model.ArticleModel, 0, len(*list))
	for _, v := range *list {
		res = append(res, ArticleDOToModel(&v))
	}
	return res
}
