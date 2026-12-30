package result

import "time"

// NewsItemResult 是独立用例结果；HTTP响应由API层投影。
type NewsItemResult struct {
	Categories  []string           `json:"categories"`
	Project     *NewsProjectResult `json:"project,omitempty"`
	Family      string             `json:"family"`
	Kind        string             `json:"kind"`
	ID          string             `json:"id"`
	SourceID    string             `json:"source_id"`
	Topic       string             `json:"topic"`
	Title       string             `json:"title"`
	URL         string             `json:"url"`
	Summary     string             `json:"summary"`
	PublishedAt time.Time          `json:"published_at"`
}

// NewsProjectResult 是独立用例结果；HTTP响应由API层投影。
type NewsProjectResult struct {
	Stars    int64  `json:"stars"`
	Language string `json:"language"`
}

// NewsSourceResult 是独立用例结果；HTTP响应由API层投影。
type NewsSourceResult struct {
	Format      string     `json:"format"`
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Topic       string     `json:"topic"`
	URL         string     `json:"url"`
	LastSuccess *time.Time `json:"last_success"`
	Stale       bool       `json:"stale"`
}

// NewsListResult 是独立用例结果；HTTP响应由API层投影。
type NewsListResult struct {
	List       []NewsItemResult   `json:"list"`
	Sources    []NewsSourceResult `json:"sources"`
	Total      int                `json:"total"`
	Page       int                `json:"page"`
	Pages      int                `json:"pages"`
	CheckedAt  *time.Time         `json:"checked_at"`
	Refreshing bool               `json:"refreshing"`
}
