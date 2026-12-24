package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) userRouter(v1 *gin.RouterGroup) {
	g := v1.Group("/user")
	h := handler.NewUserHandler(r.c.UserApp)

	g.POST("/register", h.Register)
	g.GET("/findUserByNickname", h.FindUserByNickname)
	g.POST("/login", h.Login)

	g.Use(middleware.DefaultUserAuth())
	{
		g.GET("/getInfo", h.GetInfo)
		g.POST("/updatePWD", h.UpdatePWD)
		g.POST("/logout", h.Logout)
		g.POST("/updateUserInfo", h.UpdateUserInfo) // 改成 POST + 登录后
		g.POST("/uploadAvatar", handler.NewAvatarHandler(r.c.AvatarApp).UploadUser)
	}
}
