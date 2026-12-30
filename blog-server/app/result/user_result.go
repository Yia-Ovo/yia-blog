package result

import "time"

// PublicUserInfoResult 是独立用例结果；HTTP响应由API层投影。
type PublicUserInfoResult struct {
	ID        uint64 `json:"id"`
	NickName  string `json:"nick_name"`
	Avatar    string `json:"avatar"`
	Signature string `json:"signature"`
}

// UserBaseResult 是独立用例结果；HTTP响应由API层投影。
type UserBaseResult struct {
	ID           uint64 `json:"id"`
	NickName     string `json:"nick_name"`
	Avatar       string `json:"avatar"`
	Status       int    `json:"status"`
	TokenVersion uint64 `json:"-"`
	Gender       int    `json:"gender"`
	Signature    string `json:"signature"`
	Email        string `json:"email"`
}

// UserInfoResult 是独立用例结果；HTTP响应由API层投影。
type UserInfoResult struct {
	UserBaseResult
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreateAt    time.Time  `json:"create_at"`
	UpdateAt    time.Time  `json:"update_at"`
}

// UserLoginResult 是独立用例结果；HTTP响应由API层投影。
type UserLoginResult struct {
	Token  string         `json:"token"`
	Expire string         `json:"expire"`
	Data   UserBaseResult `json:"data"`
}
