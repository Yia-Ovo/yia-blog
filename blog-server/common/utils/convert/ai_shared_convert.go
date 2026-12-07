package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// AISharedViewToDTO 保留共享接口的分页协议，将应用结果转换为HTTP响应。
func AISharedViewToDTO(view *do.AISharedView) *dto.AISharedView {
	if view == nil {
		return nil
	}
	result := &dto.AISharedView{
		Revision: view.Revision, Context: view.Context, ContextHash: view.ContextHash,
		NextAfter: view.NextAfter, NextBefore: view.NextBefore, Total: view.Total,
		Messages: []dto.AISharedMessage{},
	}
	for _, message := range view.Messages {
		result.Messages = append(result.Messages, dto.AISharedMessage{
			ID: message.ID, Source: message.Source, Role: message.Role,
			Content: message.Content, CreateAt: message.CreateAt,
		})
	}
	return result
}
