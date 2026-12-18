package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"github.com/gin-gonic/gin"
)

func (h *AIHandler) PrepareFork(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIForkReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.PrepareFork(ctx, service.AIForkCommand{AdminID: id, ID: req.ID, ImportID: req.ImportID, ModelKey: req.ModelKey})
	aiWrite(c, value, err)
}
func (h *AIHandler) ForkSource(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIImportReq
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.ForkSource(ctx, id, req.ID, req.Before)
	aiWrite(c, value, err)
}
