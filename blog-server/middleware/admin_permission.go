package middleware

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"blog-server/ioc"

	"github.com/gin-gonic/gin"
)

// AdminPermissionAuth 将管理员权限点校验交给领域服务，入口不实现角色或所有者规则。
func AdminPermissionAuth(permission string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		value, exists := ctx.Get(consts.AdminIDKey)
		id, ok := value.(uint64)
		if !exists || !ok || id == 0 || ioc.AppContainer == nil || ioc.AppContainer.AdminAuthorizationDomain == nil {
			response.WriteResp(ctx, nil, common.PermissionDeniedErr)
			ctx.Abort()
			return
		}
		if err := ioc.AppContainer.AdminAuthorizationDomain.RequirePermission(ctx.Request.Context(), id, permission); err != nil {
			errno, ok := err.(common.Errno)
			if !ok {
				errno = common.ServerErr
			}
			response.WriteResp(ctx, nil, errno)
			ctx.Abort()
			return
		}
		ctx.Next()
	}
}
