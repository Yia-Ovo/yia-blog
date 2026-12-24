package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"

	"github.com/gin-gonic/gin"
)

func (r *Router) adminRouter(v1 *gin.RouterGroup) {
	g := v1.Group("/admin")
	h := handler.NewAdminHandler(r.c.AdminApp)
	users := handler.NewUserManagementHandler(r.c.UserManagementApp)

	// 1. 公开接口（无需登录）
	g.POST("/login", h.Login)

	// 2. 登录接口（所有管理员可用）
	adminAuth := g.Group("/")
	adminAuth.Use(middleware.DefaultAdminAuth())
	{
		adminAuth.GET("/getInfo", h.GetInfo)
		adminAuth.POST("/updatePWD", h.UpdatePWD)
		adminAuth.POST("/logout", h.Logout)
		adminAuth.POST("/updateAdminInfo", h.UpdateAdminInfo)
		adminAuth.POST("/uploadAvatar", handler.NewAvatarHandler(r.c.AvatarApp).UploadAdmin)
	}

	// 3. 账号管理按权限点授权；唯一所有者规则由领域层执行。
	adminSuper := g.Group("/")
	adminSuper.Use(middleware.DefaultAdminAuth())
	{
		adminSuper.POST("/create", middleware.AdminPermissionAuth("admins.create"), h.CreateAdmin)
		adminSuper.GET("/list", middleware.AdminPermissionAuth("admins.read"), h.ListAdmin)
		adminSuper.POST("/updateStatus", middleware.AdminPermissionAuth("admins.status"), h.UpdateAdminStatus)
		adminSuper.POST("/resetPWD", middleware.AdminPermissionAuth("admins.password"), h.ResetAdminPWD)
		adminSuper.POST("/updateAdminRole", middleware.AdminPermissionAuth("admins.roles"), h.UpdateAdminRole)
		adminSuper.GET("/roleAudits", middleware.AdminPermissionAuth("audit.read"), h.ListAdminRoleAudits)
		adminSuper.GET("/users", middleware.AdminPermissionAuth("users.read"), users.ListUsers)
		adminSuper.POST("/users/status", middleware.AdminPermissionAuth("users.status"), users.UpdateUserStatus)
	}
}
