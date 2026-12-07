package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"github.com/gin-gonic/gin"
	"strconv"
)

func (h *AIHandler) Shared(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	after, err := strconv.ParseUint(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	view, err := h.app.Shared(ctx, id, after)
	aiWrite(c, convert.AISharedViewToDTO(view), err)
}
func (h *AIHandler) SyncShared(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 2<<20)
	defer cancel()
	var req dto.AISharedSyncReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AISharedSyncCommand{Context: req.Context, BaseContextHash: req.BaseContextHash, After: req.After, WebConversationID: req.WebConversationID}
	for _, m := range req.Messages {
		cmd.Messages = append(cmd.Messages, do.AISharedMessage{ID: m.ID, Source: m.Source, Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
	}
	view, err := h.app.SyncShared(ctx, bridgeToken(c), cmd)
	aiWrite(c, convert.AISharedViewToDTO(view), err)
}
