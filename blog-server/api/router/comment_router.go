package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) commentRouter(v1 *gin.RouterGroup) {
	g := v1.Group("/comment")
	h := handler.NewCommentHandler(r.c.CommentApp)

	g.GET("/listComment", h.ListCommentByPage)
	g.GET("/getCommentById", h.GetCommentByID)
	g.GET("/getArticleCommentCount", h.GetArticleCommentCount)

	moderation := handler.NewCommentModerationHandler(r.c.CommentModerationApp)
	adminGroup := g.Group("/")
	adminGroup.Use(middleware.DefaultAdminAuth(), middleware.AdminPermissionAuth("comment.review"))
	{
		adminGroup.GET("/listAdminComments", moderation.ListAdminComments)
		adminGroup.POST("/reviewComment", moderation.ReviewComment)
	}

	g.Use(middleware.DefaultUserAuth())
	{
		g.POST("/createComment", h.CreateComment)
		g.POST("/updateComment", h.UpdateComment)
		g.POST("/deleteComment", h.DeleteComment)
		g.POST("/likeComment", h.LikeComment)
		g.POST("/unlikeComment", h.DisLikeComment)
	}
}
