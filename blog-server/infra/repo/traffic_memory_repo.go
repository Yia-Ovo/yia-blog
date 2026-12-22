package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"sync"
	"sync/atomic"
	"time"
)

type atomicSecondBucket struct {
	epoch       atomic.Int64
	requests    atomic.Int64
	status2xx   atomic.Int64
	status4xx   atomic.Int64
	status5xx   atomic.Int64
	rateLimited atomic.Int64
	shed        atomic.Int64
	latencyUs   atomic.Int64
	hist        [10]atomic.Int64
	resetMu     sync.Mutex // 仅跨秒切换桶时短持有，同秒热路径纯 atomic 零锁。
}

func (b *atomicSecondBucket) prepare(epoch int64) bool {
	cur := b.epoch.Load()
	if cur == epoch {
		return true
	}
	if cur > epoch {
		return false
	}
	b.resetMu.Lock()
	defer b.resetMu.Unlock()
	cur = b.epoch.Load()
	if cur == epoch {
		return true
	}
	if cur > epoch {
		return false
	}
	// 先置哨兵值 -1 再清零计数，避免 Snapshot 读到跨秒清零中的撕裂中间态。
	b.epoch.Store(-1)
	b.requests.Store(0)
	b.status2xx.Store(0)
	b.status4xx.Store(0)
	b.status5xx.Store(0)
	b.rateLimited.Store(0)
	b.shed.Store(0)
	b.latencyUs.Store(0)
	for i := range b.hist {
		b.hist[i].Store(0)
	}
	b.epoch.Store(epoch)
	return true
}

type routeKey struct {
	method string
	route  string
}

type atomicRouteCounter struct {
	method      string
	route       string
	requests    atomic.Int64
	errors5xx   atomic.Int64
	rateLimited atomic.Int64
	latencyUs   atomic.Int64
}

// TrafficMemoryRepo 基于 60 秒原子环形时间窗 + 有界路由表实现低竞争实时并发流量监控。
type TrafficMemoryRepo struct {
	startedAt        time.Time
	maxInFlight      int64
	inFlight         atomic.Int64
	peakInFlight     atomic.Int64
	totalRequests    atomic.Int64
	total5xx         atomic.Int64
	totalRateLimited atomic.Int64
	totalShed        atomic.Int64
	buckets          [consts.TrafficWindowSeconds]atomicSecondBucket

	routesMu sync.RWMutex
	routes   map[routeKey]*atomicRouteCounter
}

func NewTrafficMemoryRepo(maxInFlight int) *TrafficMemoryRepo {
	if maxInFlight <= 0 {
		maxInFlight = consts.TrafficDefaultMaxInFlight
	}
	return &TrafficMemoryRepo{
		startedAt:   time.Now(),
		maxInFlight: int64(maxInFlight),
		routes:      make(map[routeKey]*atomicRouteCounter, 32),
	}
}

func (r *TrafficMemoryRepo) IncInFlight() int64 {
	current := r.inFlight.Add(1)
	// CAS 无锁更新历史并发峰值。
	for {
		peak := r.peakInFlight.Load()
		if current <= peak {
			break
		}
		if r.peakInFlight.CompareAndSwap(peak, current) {
			break
		}
	}
	return current
}

func (r *TrafficMemoryRepo) DecInFlight() int64 {
	for {
		cur := r.inFlight.Load()
		if cur <= 0 {
			return 0
		}
		if r.inFlight.CompareAndSwap(cur, cur-1) {
			return cur - 1
		}
	}
}

func (r *TrafficMemoryRepo) Record(sample do.TrafficSample) {
	now := sample.At
	if now.IsZero() {
		now = time.Now()
	}
	epoch := now.Unix()
	slot := int(epoch % consts.TrafficWindowSeconds)
	if slot < 0 {
		slot += consts.TrafficWindowSeconds
	}
	bucket := &r.buckets[slot]
	bucketOK := bucket.prepare(epoch)

	r.totalRequests.Add(1)
	if bucketOK {
		bucket.requests.Add(1)
	}

	switch {
	case sample.Status >= 200 && sample.Status < 400:
		if bucketOK {
			bucket.status2xx.Add(1)
		}
	case sample.Status >= 400 && sample.Status < 500:
		if bucketOK {
			bucket.status4xx.Add(1)
		}
	case sample.Status >= 500:
		if bucketOK {
			bucket.status5xx.Add(1)
		}
		r.total5xx.Add(1)
	}
	if sample.RateLimited {
		if bucketOK {
			bucket.rateLimited.Add(1)
		}
		r.totalRateLimited.Add(1)
	}
	if sample.Shed {
		if bucketOK {
			bucket.shed.Add(1)
		}
		r.totalShed.Add(1)
	}
	us := sample.Duration.Microseconds()
	if us < 0 {
		us = 0
	}
	// 快速失败的 429/舱壁拒载不计入延迟直方图，避免在过载期拉低 P50/P95/P99。
	if bucketOK && !sample.RateLimited && !sample.Shed {
		bucket.latencyUs.Add(us)
		bucket.hist[latencyBucketIndex(sample.Duration)].Add(1)
	}

	if sample.Route != "" {
		method := sample.Method
		if sample.Route == "UNMATCHED" && !isStandardHTTPMethod(method) {
			method = "OTHER"
		}
		r.recordRoute(method, sample.Route, sample.Status >= 500, sample.RateLimited || sample.Shed, us)
	}
}

func isStandardHTTPMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func (r *TrafficMemoryRepo) recordRoute(method, route string, is5xx, limited bool, latencyUs int64) {
	// 使用结构体值作为 map 键，避免 method + " " + route 带来的热路径字符串堆分配。
	key := routeKey{method: method, route: route}
	r.routesMu.RLock()
	counter, ok := r.routes[key]
	r.routesMu.RUnlock()
	if !ok {
		r.routesMu.Lock()
		counter, ok = r.routes[key]
		if !ok {
			if len(r.routes) >= consts.TrafficMaxTrackedRoutes {
				overflow := routeKey{method: "ANY", route: "/*"}
				counter, ok = r.routes[overflow]
				if !ok {
					counter = &atomicRouteCounter{method: "ANY", route: "/*"}
					r.routes[overflow] = counter
				}
			} else {
				counter = &atomicRouteCounter{method: method, route: route}
				r.routes[key] = counter
			}
		}
		r.routesMu.Unlock()
	}
	counter.requests.Add(1)
	if is5xx {
		counter.errors5xx.Add(1)
	}
	if limited {
		counter.rateLimited.Add(1)
	}
	counter.latencyUs.Add(latencyUs)
}

func (r *TrafficMemoryRepo) Snapshot(now time.Time) do.TrafficWindowSnapshot {
	if now.IsZero() {
		now = time.Now()
	}
	currentEpoch := now.Unix()
	startEpoch := currentEpoch - consts.TrafficWindowSeconds + 1
	timeline := make([]do.TrafficBucket, consts.TrafficWindowSeconds)
	var hist [10]int64

	for i := 0; i < consts.TrafficWindowSeconds; i++ {
		sec := startEpoch + int64(i)
		slot := int(sec % consts.TrafficWindowSeconds)
		if slot < 0 {
			slot += consts.TrafficWindowSeconds
		}
		b := &r.buckets[slot]
		if b.epoch.Load() == sec {
			timeline[i] = do.TrafficBucket{
				EpochSecond: sec,
				Requests:    b.requests.Load(),
				Status2xx:   b.status2xx.Load(),
				Status4xx:   b.status4xx.Load(),
				Status5xx:   b.status5xx.Load(),
				RateLimited: b.rateLimited.Load(),
				Shed:        b.shed.Load(),
				LatencySum:  time.Duration(b.latencyUs.Load()) * time.Microsecond,
			}
			for h := range hist {
				hist[h] += b.hist[h].Load()
			}
		} else {
			timeline[i] = do.TrafficBucket{EpochSecond: sec}
		}
	}

	r.routesMu.RLock()
	routes := make([]do.TrafficRouteStat, 0, len(r.routes))
	for _, counter := range r.routes {
		req := counter.requests.Load()
		if req <= 0 {
			continue
		}
		avgMs := float64(counter.latencyUs.Load()) / 1000.0 / float64(req)
		routes = append(routes, do.TrafficRouteStat{
			Method:       counter.method,
			Route:        counter.route,
			Requests:     req,
			Errors5xx:    counter.errors5xx.Load(),
			RateLimited:  counter.rateLimited.Load(),
			AvgLatencyMs: avgMs,
		})
	}
	r.routesMu.RUnlock()

	return do.TrafficWindowSnapshot{
		StartedAt:        r.startedAt,
		Now:              now,
		WindowSeconds:    consts.TrafficWindowSeconds,
		MaxInFlight:      r.maxInFlight,
		InFlight:         r.inFlight.Load(),
		PeakInFlight:     r.peakInFlight.Load(),
		TotalRequests:    r.totalRequests.Load(),
		Total5xx:         r.total5xx.Load(),
		TotalRateLimited: r.totalRateLimited.Load(),
		TotalShed:        r.totalShed.Load(),
		Buckets:          timeline,
		LatencyHistogram: hist,
		TopRoutes:        routes,
	}
}

func latencyBucketIndex(d time.Duration) int {
	ms := d.Milliseconds()
	for i, bound := range consts.TrafficLatencyBoundsMs {
		if ms <= bound {
			return i
		}
	}
	return len(consts.TrafficLatencyBoundsMs)
}
