package repo

import (
	"blog-server/domain/do"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// singleLockLimiter 仅用于基准测试对照：模拟未做分片时的全局单互斥锁令牌桶。
type singleLockLimiter struct {
	mu      sync.Mutex
	entries map[string]*tokenBucketEntry
	rate    float64
	burst   float64
}

func (l *singleLockLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		e = &tokenBucketEntry{tokens: l.burst, lastRefill: now, lastSeen: now}
		l.entries[key] = e
	} else if elapsed := now.Sub(e.lastRefill).Seconds(); elapsed > 0 {
		e.tokens = math.Min(l.burst, e.tokens+elapsed*l.rate)
		e.lastRefill = now
	}
	e.lastSeen = now
	if e.tokens >= 1 {
		e.tokens--
		return true
	}
	return false
}

// BenchmarkTrafficMonitorRecordParallel 验证 60s 原子环形窗 + 结构体路由键在并发热路径下是否达到零堆分配（0 allocs/op）。
func BenchmarkTrafficMonitorRecordParallel(b *testing.B) {
	monitor := NewTrafficMemoryRepo(256)
	now := time.Now().Truncate(time.Second)
	routes := []string{
		"/api/blog/v1/article/listArticle",
		"/api/blog/v1/article/getArticleById",
		"/api/blog/v1/category/listCategory",
		"/api/blog/v1/comment/listComment",
	}
	// 预热路由模板，测真实稳态热路径。
	for _, r := range routes {
		monitor.Record(do.TrafficSample{Method: "GET", Route: r, Status: 200, Duration: 12 * time.Millisecond, At: now})
	}

	var seq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			i := seq.Add(1)
			monitor.IncInFlight()
			monitor.Record(do.TrafficSample{
				Method:   "GET",
				Route:    routes[i%uint64(len(routes))],
				Status:   200,
				Duration: 15 * time.Millisecond,
				At:       now,
			})
			monitor.DecInFlight()
		}
	})
}

// BenchmarkTrafficGuardSharded32Parallel 与 BenchmarkTrafficGuardSingleLockParallel 直观量化 32 分片锁对高并发的吞吐收益。
func BenchmarkTrafficGuardSharded32Parallel(b *testing.B) {
	guard := NewTrafficGuardMemoryRepo(256, 1_000_000, 1_000_000)
	ips := make([]string, 256)
	for i := range ips {
		ips[i] = fmt.Sprintf("203.0.113.%d", i)
	}
	now := time.Now()
	for _, ip := range ips {
		guard.AllowClient(ip, now)
	}

	var seq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			i := seq.Add(1)
			guard.AllowClient(ips[i&255], now)
		}
	})
}

func BenchmarkTrafficGuardSingleLockParallel(b *testing.B) {
	limiter := &singleLockLimiter{entries: make(map[string]*tokenBucketEntry, 256), rate: 1_000_000, burst: 1_000_000}
	ips := make([]string, 256)
	for i := range ips {
		ips[i] = fmt.Sprintf("203.0.113.%d", i)
	}
	now := time.Now()
	for _, ip := range ips {
		limiter.allow(ip, now)
	}

	var seq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			i := seq.Add(1)
			limiter.allow(ips[i&255], now)
		}
	})
}

func BenchmarkTrafficGuardBulkheadParallel(b *testing.B) {
	guard := NewTrafficGuardMemoryRepo(512, 1000, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if release, ok := guard.AcquireInFlight(); ok {
				release()
			}
		}
	})
}
