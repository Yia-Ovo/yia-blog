package result

// ArticleImageUploadResult 是独立用例结果；HTTP响应由API层投影。
type ArticleImageUploadResult struct {
	URL         string `json:"url"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	ContentType string `json:"content_type"`
}
