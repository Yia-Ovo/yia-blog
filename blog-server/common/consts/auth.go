package consts

const (
	UserTokenBlackListPrefix  = "user:token:blacklist:"  // 用户Token黑名单
	AdminTokenBlackListPrefix = "admin:token:blacklist:" // 管理员Token黑名单

	UserTokenKey     = "Authorization"       // 用户Token请求头
	AdminTokenKey    = "Admin-Authorization" // 管理员Token请求头
	CustomerUserKey  = "customer_user"       // Gin Context中存储用户信息的key
	CustomerAdminKey = "customer_admin"      // Gin Context中存储管理员信息的key
	UserIDKey        = "user_id"             // Gin Context中存储用户ID的key
	AdminIDKey       = "admin_id"            // Gin Context中存储管理员ID的key
	AdminRoleKey     = "admin_role"          // Gin Context中存储管理员角色的key

	IsEnable  = 1
	IsDisable = -1
)
