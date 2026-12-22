package dto

import "time"

// TrafficPublicSummaryDTO 面向公开看板的服务可用性与实时负载摘要；不含内部路由或敏感进程详情。
type TrafficPublicSummaryDTO struct {
	Status         string    `json:"status"`
	UptimeSeconds  int64     `json:"uptime_seconds"`
	WindowSeconds  int       `json:"window_seconds"`
	WindowRequests int64     `json:"window_requests"`
	CurrentRPS     float64   `json:"current_rps"`
	SuccessRate    *float64  `json:"success_rate"` // 无样本时返回 null，避免误导。
	P95LatencyMs   int64     `json:"p95_latency_ms"`
	InFlight       int64     `json:"in_flight"`
	PeakInFlight   int64     `json:"peak_in_flight"`
	MaxInFlight    int64     `json:"max_in_flight"`
	ObservedAt     time.Time `json:"observed_at"`
}

// TrafficBucketDTO 表示滑动窗口内单秒流量桶。
type TrafficBucketDTO struct {
	EpochSecond  int64   `json:"epoch_second"`
	Requests     int64   `json:"requests"`
	Status2xx    int64   `json:"status_2xx"`
	Status4xx    int64   `json:"status_4xx"`
	Status5xx    int64   `json:"status_5xx"`
	RateLimited  int64   `json:"rate_limited"`
	Shed         int64   `json:"shed"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// TrafficRouteStatDTO 表示单个归一化接口模板的吞吐与耗时热点。
type TrafficRouteStatDTO struct {
	Method       string  `json:"method"`
	Route        string  `json:"route"`
	Requests     int64   `json:"requests"`
	Errors5xx    int64   `json:"errors_5xx"`
	RateLimited  int64   `json:"rate_limited"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// TrafficRuntimeDTO 反映 Go 进程并发运行时摘要。
type TrafficRuntimeDTO struct {
	Goroutines  int     `json:"goroutines"`
	HeapAllocMB float64 `json:"heap_alloc_mb"`
	NumGC       uint32  `json:"num_gc"`
}

// TrafficAdminMetricsDTO 面向已启用管理员的完整实时并发流量监控数据。
type TrafficAdminMetricsDTO struct {
	Summary          TrafficPublicSummaryDTO `json:"summary"`
	P50LatencyMs     int64                   `json:"p50_latency_ms"`
	P95LatencyMs     int64                   `json:"p95_latency_ms"`
	P99LatencyMs     int64                   `json:"p99_latency_ms"`
	Window4xx        int64                   `json:"window_4xx"`
	Window5xx        int64                   `json:"window_5xx"`
	WindowLimited    int64                   `json:"window_limited"`
	WindowShed       int64                   `json:"window_shed"`
	TotalRequests    int64                   `json:"total_requests"`
	Total5xx         int64                   `json:"total_5xx"`
	TotalRateLimited int64                   `json:"total_rate_limited"`
	TotalShed        int64                   `json:"total_shed"`
	Runtime          TrafficRuntimeDTO       `json:"runtime"`
	Timeline         []TrafficBucketDTO      `json:"timeline"`
	TopRoutes        []TrafficRouteStatDTO   `json:"top_routes"`
}
