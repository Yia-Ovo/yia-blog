package router

import (
	"blog-server/api/handler"
	"github.com/gin-gonic/gin"
)

func (r *Router) newsRouter(v1 *gin.RouterGroup) {
	v1.GET("/news/list", handler.NewNewsHandler(r.c.NewsApp).List)
}
