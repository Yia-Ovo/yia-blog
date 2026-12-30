package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// QuoteDOToResp 将领域一言对象转换为响应 DTO；nil 入参返回 nil。
func QuoteDOToResp(item *do.QuoteDO) *dto.QuoteItemResp {
	if item == nil {
		return nil
	}
	return &dto.QuoteItemResp{
		ID:        item.ID,
		Text:      item.Text,
		Author:    item.Author,
		Source:    item.Source,
		SourceURL: item.SourceURL,
		Category:  item.Category,
		Lang:      item.Lang,
	}
}
