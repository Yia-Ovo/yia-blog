package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"github.com/gin-gonic/gin"
)

func (h *AIHandler) MessageAction(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIMessageActionReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	result, err := h.app.MessageAction(ctx, service.AIMessageActionCommand{AdminID: id, ConversationID: req.ConversationID, MessageID: req.MessageID, Action: req.Action})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	aiWrite(c, convert.AIConversationToDTO(*result, true), nil)
}
