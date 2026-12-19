package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// CloudSync 供电脑端 yia-link 在开机时只读拉取关机期间手机云端对话增量。
func (h *AIHandler) CloudSync(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AICloudSyncReq
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	var after time.Time
	if raw := strings.TrimSpace(req.After); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			aiWrite(c, nil, common.ParamErr.WithMsg("after 须为 RFC3339 时间格式"))
			return
		}
		after = parsed
	}
	view, err := h.app.CloudSync(ctx, bridgeToken(c), service.AICloudSyncCommand{
		After: after,
		Limit: req.Limit,
	})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	resp := dto.AICloudSyncResp{
		Conversations: make([]dto.AICloudSyncConversationDTO, 0, len(view.Conversations)),
		HasMore:       view.HasMore,
	}
	if !view.LatestAt.IsZero() {
		resp.LatestAt = view.LatestAt.UTC().Format(time.RFC3339Nano)
	}
	for _, conv := range view.Conversations {
		item := dto.AICloudSyncConversationDTO{
			ID:       conv.ID,
			Title:    conv.Title,
			ModelKey: conv.ModelKey,
			UpdateAt: conv.UpdateAt,
			Messages: make([]dto.AICloudSyncMessageDTO, 0, len(conv.Messages)),
		}
		for _, m := range conv.Messages {
			item.Messages = append(item.Messages, dto.AICloudSyncMessageDTO{
				ID:       m.ID,
				ModelKey: m.ModelKey,
				Role:     m.Role,
				Content:  m.Content,
				CreateAt: m.CreateAt,
			})
		}
		resp.Conversations = append(resp.Conversations, item)
	}
	aiWrite(c, resp, nil)
}
