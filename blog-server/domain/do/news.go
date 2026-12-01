package do

import "time"

// NewsSource 是受信任的官方来源；FeedURL 不接受访问者提交。
type NewsSource struct {
	ID, Name, Topic, HomeURL, FeedURL, Format string
}

// NewsFeedEntry 是订阅提供的候选信息，Summary 已转为纯文本；发布前仍须领域校验。
type NewsFeedEntry struct {
	Title, URL, Summary string
	PublishedAt         time.Time
	Categories          []string
	Project             *NewsProject
}

// NewsProject 是 GitHub 公开仓库的统计快照，Stars 为累计数量；更新时间沿用条目的 PublishedAt。
type NewsProject struct {
	Stars    int64  `json:"stars"`
	Language string `json:"language"`
}

// NewsItem 只保留官方标题、短摘要和原文地址，不保存完整文章。
type NewsItem struct {
	ID          string       `json:"id"`
	SourceID    string       `json:"source_id"`
	Topic       string       `json:"topic"`
	Title       string       `json:"title"`
	URL         string       `json:"url"`
	Summary     string       `json:"summary"`
	PublishedAt time.Time    `json:"published_at"`
	Project     *NewsProject `json:"project,omitempty"`
}

// NewsSourceState.LastSuccess 为最后一次有效订阅读取时间，不是文章发布时间。
type NewsSourceState struct {
	ID          string    `json:"id"`
	LastSuccess time.Time `json:"last_success"`
	Available   bool      `json:"available"`
}

// NewsSnapshot 独立于博客文章，版本仅用于快照兼容；Items 为每个来源最近的有界列表。
type NewsSnapshot struct {
	Version   int               `json:"version"`
	CheckedAt time.Time         `json:"checked_at"`
	Items     []NewsItem        `json:"items"`
	Sources   []NewsSourceState `json:"sources"`
}

type NewsPage struct {
	Items              []NewsItem
	Total, Page, Pages int
}
