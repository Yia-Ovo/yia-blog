package middleware

import (
	"blog-server/common"
	"blog-server/common/utils/jwt"
	"blog-server/ioc"
	"context"
)

// CheckAIProjectLinkAdminStream 复用双 JWT 管理员通道的只读校验，长连接撤权时不写入 SSE 正文。
func CheckAIProjectLinkAdminStream(ctx context.Context, expectedID uint64, rawToken string) error {
	token := jwt.ExtractToken(rawToken)
	claims, errno := jwt.ParseTokenToAdminWithCtx(ctx, token)
	if !errno.IsOk() {
		return errno
	}
	if claims == nil || claims.ID != expectedID || expectedID == 0 {
		return common.PermissionDeniedErr
	}
	c := ioc.AppContainer
	if c == nil || c.AdminRedis == nil || c.AdminAuthorizationDomain == nil {
		return common.ServerErr
	}
	online, err := c.AdminRedis.IsAdminOnlineToken(ctx, expectedID, token)
	if err != nil {
		return common.ServerErr
	}
	if !online {
		return common.LoginNotLoginErr
	}
	blacklisted, err := c.AdminRedis.IsAdminTokenBlacklisted(ctx, token)
	if err != nil {
		return common.ServerErr
	}
	if blacklisted {
		return common.LoginNotLoginErr
	}
	admin, err := c.AdminAuthorizationDomain.AuthorizedAdmin(ctx, expectedID)
	if err != nil {
		return err
	}
	if admin == nil || admin.TokenVersion != claims.TokenVersion {
		return common.LoginNotLoginErr
	}
	return c.AdminAuthorizationDomain.RequirePermission(ctx, expectedID, "admins.roles")
}
