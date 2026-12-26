package consts

import "time"

const (
	TrafficWindowSeconds       = 60
	TrafficMaxTrackedRoutes    = 128
	TrafficLimiterShards       = 32
	TrafficMaxEntriesPerShard  = 512
	TrafficDefaultMaxInFlight  = 256
	TrafficDefaultMaxStreams   = 32
	TrafficDefaultIPRatePerSec = 30.0
	TrafficDefaultIPBurst      = 60
	TrafficIdleEntryTTL        = 3 * time.Minute
	TrafficDegradedErrorRate   = 0.05
	TrafficOverloadedRatio     = 0.85
	TrafficQueryTimeout        = 3 * time.Second
	TrafficHealthHealthy       = "healthy"
	TrafficHealthDegraded      = "degraded"
	TrafficHealthOverloaded    = "overloaded"
	TrafficHealthIdle          = "idle"
	TrafficBizCodeContextKey   = "traffic_biz_code"
)

// TrafficLatencyBoundsMs 定义固定 10 个延迟直方图上界（最后一个桶代表 >5000ms），避免热路径排序拷贝。
var TrafficLatencyBoundsMs = [...]int64{5, 15, 50, 100, 250, 500, 1000, 2500, 5000}
