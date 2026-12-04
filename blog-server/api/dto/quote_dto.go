package dto

// QuoteDailyReq 查询每日一言的请求参数，date 为可选 YYYY-MM-DD。
type QuoteDailyReq struct {
	Date string `form:"date" binding:"max=16"`
}

// QuoteRandomReq 查询随机一言的请求参数，exclude 为可选待排除的一言 ID。
type QuoteRandomReq struct {
	Exclude string `form:"exclude" binding:"max=64"`
}

// QuoteItemResp 对外展示的单条一言数据。
type QuoteItemResp struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Author    string `json:"author,omitempty"`
	Source    string `json:"source,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	Category  string `json:"category,omitempty"`
	Lang      string `json:"lang"`
}

// QuoteResp 一言接口统一业务响应；上游降级仍返回成功信封，不阻断首页其他区域。
type QuoteResp struct {
	Status string         `json:"status"`
	Stale  bool           `json:"stale"`
	Quote  *QuoteItemResp `json:"quote"`
	Reason string         `json:"reason,omitempty"`
}
