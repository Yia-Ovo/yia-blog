package repo

import (
	"blog-server/domain/do"
	"time"
)

// TrafficMonitorRepo 负责无锁/低竞争的实时请求计数、在途并发与时间窗采样。
type TrafficMonitorRepo interface {
	IncInFlight() int64
	DecInFlight() int64
	Record(sample do.TrafficSample)
	Snapshot(now time.Time) do.TrafficWindowSnapshot
}

// TrafficGuardRepo 负责全局并发舱壁（Bulkhead）与按客户端分片的令牌桶限流。
type TrafficGuardRepo interface {
	MaxInFlight() int
	AcquireInFlight() (release func(), ok bool)
	AllowClient(key string, now time.Time) (allowed bool, retryAfterSeconds int)
}
