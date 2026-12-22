package repo

import (
	"blog-server/common/consts"
	"hash/fnv"
	"math"
	"sync"
	"time"
)

type tokenBucketEntry struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

type limiterShard struct {
	mu      sync.Mutex
	entries map[string]*tokenBucketEntry
}

// TrafficGuardMemoryRepo 组合了全局并发舱壁信号量（chan struct{}）与 32 分片 IP 令牌桶。
// 分片锁将高并发锁争用降低至 1/32，且单分片带容量上限与惰性过期清理，防止随机 IP 耗尽内存。
type TrafficGuardMemoryRepo struct {
	sem         chan struct{}
	maxInFlight int
	ratePerSec  float64
	burst       float64
	shards      [consts.TrafficLimiterShards]limiterShard
}

func NewTrafficGuardMemoryRepo(maxInFlight int, ratePerSec float64, burst int) *TrafficGuardMemoryRepo {
	if maxInFlight <= 0 {
		maxInFlight = consts.TrafficDefaultMaxInFlight
	}
	if ratePerSec <= 0 {
		ratePerSec = consts.TrafficDefaultIPRatePerSec
	}
	if burst <= 0 {
		burst = consts.TrafficDefaultIPBurst
	}
	r := &TrafficGuardMemoryRepo{
		sem:         make(chan struct{}, maxInFlight),
		maxInFlight: maxInFlight,
		ratePerSec:  ratePerSec,
		burst:       float64(burst),
	}
	for i := range r.shards {
		r.shards[i].entries = make(map[string]*tokenBucketEntry, 16)
	}
	return r
}

func (r *TrafficGuardMemoryRepo) MaxInFlight() int {
	return r.maxInFlight
}

// AcquireInFlight 非阻塞申请并发舱壁名额，超载时立即返回 false 实施快速失败。
func (r *TrafficGuardMemoryRepo) AcquireInFlight() (func(), bool) {
	select {
	case r.sem <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() { <-r.sem })
		}, true
	default:
		return nil, false
	}
}

func (r *TrafficGuardMemoryRepo) AllowClient(key string, now time.Time) (bool, int) {
	if key == "" {
		return true, 0
	}
	if now.IsZero() {
		now = time.Now()
	}
	shard := &r.shards[shardIndex(key)]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	entry, ok := shard.entries[key]
	if !ok {
		if len(shard.entries) >= consts.TrafficMaxEntriesPerShard {
			evictShardEntries(shard.entries, now)
		}
		entry = &tokenBucketEntry{
			tokens:     r.burst,
			lastRefill: now,
			lastSeen:   now,
		}
		shard.entries[key] = entry
	} else {
		elapsed := now.Sub(entry.lastRefill).Seconds()
		if elapsed > 0 {
			entry.tokens = math.Min(r.burst, entry.tokens+elapsed*r.ratePerSec)
			entry.lastRefill = now
		}
		entry.lastSeen = now
	}
	if entry.tokens >= 1.0 {
		entry.tokens -= 1.0
		return true, 0
	}
	needed := 1.0 - entry.tokens
	retry := int(math.Ceil(needed / r.ratePerSec))
	if retry < 1 {
		retry = 1
	}
	return false, retry
}

func shardIndex(key string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return h.Sum32() % consts.TrafficLimiterShards
}

func evictShardEntries(entries map[string]*tokenBucketEntry, now time.Time) {
	cutoff := now.Add(-consts.TrafficIdleEntryTTL)
	for k, v := range entries {
		if v.lastSeen.Before(cutoff) {
			delete(entries, k)
		}
	}
	// 若依然满载，淘汰最旧的一批键，保证内存严格有界。
	if len(entries) >= consts.TrafficMaxEntriesPerShard {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range entries {
			if oldestKey == "" || v.lastSeen.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.lastSeen
			}
		}
		if oldestKey != "" {
			delete(entries, oldestKey)
		}
	}
}
