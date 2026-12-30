package result

import "time"

// AdminBaseResult 是独立用例结果；HTTP响应由API层投影。
type AdminBaseResult struct {
	ID           uint64   `json:"id"`
	AdminName    string   `json:"admin_name"`
	Avatar       string   `json:"avatar"`
	Role         int      `json:"role"`
	Status       int      `json:"status"`
	TokenVersion uint64   `json:"-"`
	Email        string   `json:"email"`
	Remark       string   `json:"remark"`
	Permissions  []string `json:"permissions"`
	ArticleScope string   `json:"article_scope"`
	IsOwner      bool     `json:"is_owner"`
}

// AdminInfoResult 是独立用例结果；HTTP响应由API层投影。
type AdminInfoResult struct {
	AdminBaseResult
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreateAt    time.Time  `json:"create_at"`
	UpdateAt    time.Time  `json:"update_at"`
}

// AdminLoginResult 是独立用例结果；HTTP响应由API层投影。
type AdminLoginResult struct {
	Token  string          `json:"token"`
	Expire string          `json:"expire"`
	Data   AdminBaseResult `json:"data"`
}

// AdminListResult 是独立用例结果；HTTP响应由API层投影。
type AdminListResult struct {
	List     []AdminInfoResult `json:"list"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// AdminRoleAuditResult 是独立用例结果；HTTP响应由API层投影。
type AdminRoleAuditResult struct {
	ID           uint64    `json:"id"`
	OperatorID   uint64    `json:"operator_id"`
	TargetID     uint64    `json:"target_id"`
	Action       string    `json:"action"`
	BeforeRole   int       `json:"before_role"`
	AfterRole    int       `json:"after_role"`
	BeforeStatus int       `json:"before_status"`
	AfterStatus  int       `json:"after_status"`
	CreateAt     time.Time `json:"create_at"`
}

// AdminRoleAuditListResult 是独立用例结果；HTTP响应由API层投影。
type AdminRoleAuditListResult struct {
	List     []AdminRoleAuditResult `json:"list"`
	Total    int64                  `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
}
