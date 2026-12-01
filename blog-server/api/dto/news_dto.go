package dto

import "time"

// NewsListReq 仅接受固定主题、视图、来源方向和页码，不接受来源 URL 或客户端内容。
type NewsListReq struct {
	Category string `form:"category" binding:"omitempty,oneof=text image video audio tool tutorial project new-project"`
	Family   string `form:"family" binding:"omitempty,oneof=claude openai google open-source bytedance black-forest"`
	View     string `form:"view" binding:"omitempty,oneof=all focus projects"`
	Topic    string `form:"topic" binding:"omitempty,oneof=go ai engineering"`
	Page     int    `form:"page" binding:"omitempty,min=1,max=1000"`
}

type NewsItemResp struct {
	Categories  []string         `json:"categories"`
	Project     *NewsProjectResp `json:"project,omitempty"`
	Family      string           `json:"family"`
	Kind        string           `json:"kind"`
	ID          string           `json:"id"`
	SourceID    string           `json:"source_id"`
	Topic       string           `json:"topic"`
	Title       string           `json:"title"`
	URL         string           `json:"url"`
	Summary     string           `json:"summary"`
	PublishedAt time.Time        `json:"published_at"`
}

// NewsProjectResp 只返回采集时的累计 Star 和主要语言，不声称是 Trending 或每日增长。
type NewsProjectResp struct {
	Stars    int64  `json:"stars"`
	Language string `json:"language"`
}

type NewsSourceResp struct {
	Format      string     `json:"format"`
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Topic       string     `json:"topic"`
	URL         string     `json:"url"`
	LastSuccess *time.Time `json:"last_success"`
	Stale       bool       `json:"stale"`
}

type NewsListResp struct {
	List       []NewsItemResp   `json:"list"`
	Sources    []NewsSourceResp `json:"sources"`
	Total      int              `json:"total"`
	Page       int              `json:"page"`
	Pages      int              `json:"pages"`
	CheckedAt  *time.Time       `json:"checked_at"`
	Refreshing bool             `json:"refreshing"`
}
