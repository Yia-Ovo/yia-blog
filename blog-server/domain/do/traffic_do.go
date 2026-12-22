package do

import "time"

// TrafficSample 记录单次已完成 HTTP 请求的脱敏观测样本，不携带任何用户凭据或请求正文。
type TrafficSample struct {
	Method      string
	Route       string
	Status      int
	Duration    time.Duration
	RateLimited bool
	Shed        bool
	At          time.Time
}

// TrafficBucket 表示滑动时间窗内 1 秒的聚合流量统计。
type TrafficBucket struct {
	EpochSecond int64
	Requests    int64
	Status2xx   int64
	Status4xx   int64
	Status5xx   int64
	RateLimited int64
	Shed        int64
	LatencySum  time.Duration
}

// TrafficRouteStat 表示单个归一化路由模板的累计请求与延迟指标。
type TrafficRouteStat struct {
	Method       string
	Route        string
	Requests     int64
	Errors5xx    int64
	RateLimited  int64
	AvgLatencyMs float64
}

// TrafficRuntimeStats 反映当前 Go 进程的轻量运行时并发状态。
type TrafficRuntimeStats struct {
	Goroutines int
	HeapAlloc  uint64
	NumGC      uint32
}

// TrafficWindowSnapshot 是仓储层输出的 60 秒原子快照。
type TrafficWindowSnapshot struct {
	StartedAt         time.Time
	Now               time.Time
	WindowSeconds     int
	MaxInFlight       int64
	InFlight          int64
	PeakInFlight      int64
	TotalRequests     int64
	Total5xx          int64
	TotalRateLimited  int64
	TotalShed         int64
	Buckets           []TrafficBucket
	LatencyHistogram  [10]int64
	TopRoutes         []TrafficRouteStat
}

// TrafficPublicSummary 面向公开看板的健康摘要；不暴露内部路由表、内存或管理员接口信息。
type TrafficPublicSummary struct {
	Status          string
	UptimeSeconds   int64
	WindowSeconds   int
	WindowRequests  int64
	CurrentRPS      float64
	SuccessRate     *float64 // 最近时间窗无样本时为 nil，不虚报 100%。
	P95LatencyMs    int64
	InFlight        int64
	PeakInFlight    int64
	MaxInFlight     int64
	ObservedAt      time.Time
}

// TrafficAdminReport 面向已认证管理员的完整实时并发与流量报告。
type TrafficAdminReport struct {
	Summary          TrafficPublicSummary
	P50LatencyMs     int64
	P95LatencyMs     int64
	P99LatencyMs     int64
	Window4xx        int64
	Window5xx        int64
	WindowLimited    int64
	WindowShed       int64
	TotalRequests    int64
	Total5xx         int64
	TotalRateLimited int64
	TotalShed        int64
	Runtime          TrafficRuntimeStats
	Timeline         []TrafficBucket
	TopRoutes        []TrafficRouteStat
}
