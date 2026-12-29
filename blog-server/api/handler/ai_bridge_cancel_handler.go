package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"github.com/gin-gonic/gin"
)

// CancelBridge 绑定请求与登录身份，把状态裁决交给领域层。
func (h *AIHandler) CancelBridge(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AIBridgeCancelReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.CancelBridge(ctx, service.AIBridgeCancelCommand{AdminID: id, ThreadID: req.ThreadID, JobIDs: req.JobIDs})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	view := convert.AIBridgeCancelToDTO(value)
	aiWrite(c, &view, nil)
}
