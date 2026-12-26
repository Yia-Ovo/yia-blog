package router

import (
	"blog-server/api/handler"
	"github.com/gin-gonic/gin"
)

func (r *Router) aiProjectLinkRecoveryRouter(v1 *gin.RouterGroup) {
	if r.c.AIProjectLinkApp == nil {
		return
	}
	h := handler.NewAIProjectLinkHandler(r.c.AIProjectLinkApp)
	v1.POST("/device/ai/link/input/status", h.InputStatus)
}
