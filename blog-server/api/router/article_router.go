package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) articleRouter(v1 *gin.RouterGroup) {
	g := v1.Group("/article")
	h := handler.NewArticleHandler(r.c.ArticleApp)
	management := handler.NewArticleManagementHandler(r.c.ArticleManagementApp)
	images := handler.NewArticleImageHandler(r.c.ArticleImageApp)

	// 公开接口（无需登录）
	g.GET("/listArticle", h.ListArticle)
	g.GET("/getArticleById", h.GetArticleById)
	g.GET("/images/:name", images.Image)

	// 普通用户：管理自己的文章（用户 token，仅本人）
	userGroup := g.Group("/")
	userGroup.Use(middleware.DefaultUserAuth())
	{
		userGroup.GET("/listMyArticles", management.ListMyArticles)
		userGroup.GET("/getMyArticle", management.GetMyArticle)
		userGroup.POST("/uploadImage", images.UploadUser)
		userGroup.POST("/createArticle", h.CreateArticle)
		userGroup.POST("/updateArticle", h.UpdateArticle)
		userGroup.POST("/deleteArticle", h.DeleteArticle)
	}

	// 管理员：按权限点进入，领域和 SQL 进一步限制编辑本人的文章。
	adminGroup := g.Group("/")
	adminGroup.Use(middleware.DefaultAdminAuth())
	{
		adminGroup.GET("/listAdminArticles", middleware.AdminPermissionAuth("article.read"), management.ListAdminArticles)
		adminGroup.GET("/getAdminArticle", middleware.AdminPermissionAuth("article.read"), management.GetAdminArticle)
		adminGroup.POST("/adminUploadImage", middleware.AdminPermissionAuth("article.write"), images.UploadAdmin)
		adminGroup.POST("/adminCreateArticle", middleware.AdminPermissionAuth("article.write"), h.AdminCreateArticle)
		adminGroup.POST("/adminUpdateArticle", middleware.AdminPermissionAuth("article.write"), h.AdminUpdateArticle)
		adminGroup.POST("/adminDeleteArticle", middleware.AdminPermissionAuth("article.write"), h.AdminDeleteArticle)
	}
}
