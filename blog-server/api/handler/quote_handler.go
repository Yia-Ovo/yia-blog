package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"blog-server/common/utils/convert"
	"context"

	"github.com/gin-gonic/gin"
)

// QuoteHandler 提供每日一言与随机一言接口；上游不可用时降级返回，不阻断页面加载。
type QuoteHandler struct {
	app *service.QuoteAppService
}

// NewQuoteHandler 创建一言 HTTP 处理器。
func NewQuoteHandler(app *service.QuoteAppService) *QuoteHandler {
	return &QuoteHandler{app: app}
}

// Daily 获取每日一言。
func (h *QuoteHandler) Daily(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.QuoteRequestTimeout)
	defer cancel()

	var request dto.QuoteDailyReq
	if err := c.ShouldBindQuery(&request); err != nil {
		response.WriteResp(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.Daily(ctx, service.QuoteDailyCommand{Date: request.Date})
	if err != nil {
		errno, ok := err.(common.Errno)
		if !ok {
			errno = common.ServerErr
		}
		response.WriteResp(c, nil, errno)
		return
	}
	response.WriteResp(c, quoteResultToResp(value), common.OK)
}

// Random 获取随机一言。
func (h *QuoteHandler) Random(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.QuoteRequestTimeout)
	defer cancel()

	var request dto.QuoteRandomReq
	if err := c.ShouldBindQuery(&request); err != nil {
		response.WriteResp(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.Random(ctx, service.QuoteRandomCommand{Exclude: request.Exclude})
	if err != nil {
		errno, ok := err.(common.Errno)
		if !ok {
			errno = common.ServerErr
		}
		response.WriteResp(c, nil, errno)
		return
	}
	response.WriteResp(c, quoteResultToResp(value), common.OK)
}

// quoteResultToResp 只在 HTTP 边界转换字段，保留原响应形状并隐藏抓取时间等内部元数据。
func quoteResultToResp(value *service.QuoteResult) *dto.QuoteResp {
	if value == nil {
		return nil
	}
	return &dto.QuoteResp{
		Status: value.Status,
		Stale:  value.Stale,
		Quote:  convert.QuoteDOToResp(value.Quote),
		Reason: value.Reason,
	}
}
