package result

// AvatarUploadResult 是独立用例结果；HTTP响应由API层投影。
type AvatarUploadResult struct {
	Avatar string `json:"avatar"`
}
