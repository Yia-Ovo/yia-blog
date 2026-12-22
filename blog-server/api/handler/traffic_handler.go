package handler

import (
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"context"

	"github.com/gin-gonic/gin"
)

type TrafficHandler struct {
	app *service.TrafficAppService
}

func NewTrafficHandler(app *service.TrafficAppService) *TrafficHandler {
	return &TrafficHandler{app: app}
}

func (h *TrafficHandler) PublicSummary(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.TrafficQueryTimeout)
	defer cancel()
	data, err := h.app.PublicSummary(ctx)
	if err != nil {
		errno, ok := err.(common.Errno)
		if !ok {
			errno = common.ServerErr
		}
		response.WriteResp(c, nil, errno)
		return
	}
	response.WriteResp(c, data, common.OK)
}

func (h *TrafficHandler) AdminMetrics(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.TrafficQueryTimeout)
	defer cancel()
	rawID, _ := c.Get(consts.AdminIDKey)
	adminID, _ := rawID.(uint64)
	data, err := h.app.AdminMetrics(ctx, adminID)
	if err != nil {
		errno, ok := err.(common.Errno)
		if !ok {
			errno = common.ServerErr
		}
		response.WriteResp(c, nil, errno)
		return
	}
	response.WriteResp(c, data, common.OK)
}
