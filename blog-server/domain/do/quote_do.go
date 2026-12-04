package do

import "time"

// QuoteDO 表示上游名言服务返回的一条名言领域对象。
type QuoteDO struct {
	ID        string
	Text      string
	Author    string
	Source    string
	SourceURL string
	Category  string
	Lang      string
	FetchedAt time.Time
}

// QuoteDailyQueryDO 表示经领域层校验与规范化后的每日名言查询条件。
type QuoteDailyQueryDO struct {
	Date string
}

// QuoteRandomQueryDO 表示经领域层校验后的随机名言查询条件。
type QuoteRandomQueryDO struct {
	Exclude string
}
