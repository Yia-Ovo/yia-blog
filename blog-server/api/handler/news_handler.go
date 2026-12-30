package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"context"

	"github.com/gin-gonic/gin"
)

type NewsHandler struct{ app *service.NewsAppService }

func NewNewsHandler(app *service.NewsAppService) *NewsHandler { return &NewsHandler{app: app} }

func (h *NewsHandler) List(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.NewsRequestTimeout)
	defer cancel()
	var request dto.NewsListReq
	if err := c.ShouldBindQuery(&request); err != nil {
		writeNonAIResult(c, nil, common.ParamErr)
		return
	}
	if request.Page == 0 {
		request.Page = 1
	}
	value, err := h.app.List(ctx, service.NewsListCommand{Topic: request.Topic, Page: request.Page, View: request.View, Family: request.Family, Category: request.Category})
	if err != nil {
		errno, ok := err.(common.Errno)
		if !ok {
			errno = common.ServerErr
		}
		writeNonAIResult(c, nil, errno)
		return
	}
	c.Header("Cache-Control", "public, max-age=60")
	writeNonAIResult(c, value, common.OK)
}
