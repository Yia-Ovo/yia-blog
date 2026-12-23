package middleware

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/ioc"
	"context"
)

// CheckAIAdminStream 复用双 JWT 管理员通道的只读 Fail-Closed 校验，供网页 AI SSE 长连接在撤权/改密时即时断流。
func CheckAIAdminStream(ctx context.Context, expectedID uint64, rawToken string) error {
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
	if admin == nil || admin.Status != consts.AdminStatusEnabled || admin.TokenVersion != claims.TokenVersion {
		return common.LoginNotLoginErr
	}
	return nil
}
