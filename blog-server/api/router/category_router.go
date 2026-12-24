package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) categoryRouter(v1 *gin.RouterGroup) {
	g := v1.Group("/category")
	h := handler.NewCategoryHandler(r.c.CategoryApp)

	g.GET("/listCategory", h.ListCategory)
	g.GET("/getCategoryById", h.GetCategoryById)

	g.Use(middleware.DefaultAdminAuth(), middleware.AdminPermissionAuth("category.manage"))
	{
		g.POST("/createCategory", h.CreateCategory)
		g.POST("/updateCategory", h.UpdateCategory)
		g.POST("/deleteCategory", h.DeleteCategory)
	}
}
