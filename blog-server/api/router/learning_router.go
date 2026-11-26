package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"
	"github.com/gin-gonic/gin"
)

func (r *Router) learningRouter(v1 *gin.RouterGroup) {
	if r.c.LearningApp == nil {
		return
	}
	g := v1.Group("/admin/learning", middleware.DefaultAdminAuth(), middleware.AdminSuperAuth())
	h := handler.NewLearningHandler(r.c.LearningApp)
	g.GET("/documents", h.List)
	g.GET("/document", h.Document)
	g.POST("/progress", h.SaveProgress)
}
