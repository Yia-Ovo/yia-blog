package router

import (
	"blog-server/api/handler"

	"github.com/gin-gonic/gin"
)

func (r *Router) quoteRouter(v1 *gin.RouterGroup) {
	h := handler.NewQuoteHandler(r.c.QuoteApp)
	v1.GET("/quote/daily", h.Daily)
	v1.GET("/quote/random", h.Random)
}
