package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTrafficMemoryRepoConcurrentRecordingAndBoundedRoutes(t *testing.T) {
	monitor := NewTrafficMemoryRepo(128)
	now := time.Now().Truncate(time.Second)

	const workers = 32
	const perWorker = 50
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				monitor.IncInFlight()
				status := 200
				if i%25 == 0 {
					status = 500
				}
				monitor.Record(do.TrafficSample{
					Method:   "GET",
					Route:    fmt.Sprintf("/api/blog/v1/route-%d", (id*perWorker+i)%150),
					Status:   status,
					Duration: time.Duration((i%6)+1) * 10 * time.Millisecond,
					At:       now,
				})
				monitor.DecInFlight()
			}
		}(w)
	}
	wg.Wait()

	snap := monitor.Snapshot(now)
	expectedTotal := int64(workers * perWorker)
	if snap.TotalRequests != expectedTotal {
		t.Fatalf("expected %d total requests, got %d", expectedTotal, snap.TotalRequests)
	}
	if snap.InFlight != 0 {
		t.Fatalf("expected 0 in-flight after completion, got %d", snap.InFlight)
	}
	if snap.PeakInFlight < 1 || snap.PeakInFlight > workers {
		t.Fatalf("unexpected peak in-flight: %d", snap.PeakInFlight)
	}
	// 路由表严格有界（128 个具名路由 + 最多 1 个 OTHER 溢出桶）。
	if len(snap.TopRoutes) > consts.TrafficMaxTrackedRoutes+1 {
		t.Fatalf("route table exceeded bound: %d", len(snap.TopRoutes))
	}
	var bucketSum int64
	for _, b := range snap.Buckets {
		bucketSum += b.Requests
	}
	if bucketSum != expectedTotal {
		t.Fatalf("expected %d window requests, got %d", expectedTotal, bucketSum)
	}
}

func TestTrafficGuardMemoryRepoBulkheadAndShardedTokenBucket(t *testing.T) {
	guard := NewTrafficGuardMemoryRepo(2, 10, 3)

	// 1. 并发舱壁：最多同时持有 2 个名额，第 3 个非阻塞快速失败；重复 release 安全幂等。
	r1, ok1 := guard.AcquireInFlight()
	r2, ok2 := guard.AcquireInFlight()
	_, ok3 := guard.AcquireInFlight()
	if !ok1 || !ok2 || ok3 {
		t.Fatalf("unexpected bulkhead results: ok1=%v ok2=%v ok3=%v", ok1, ok2, ok3)
	}
	r1()
	r1() // 重复调用不能多释放名额。
	r3, ok4 := guard.AcquireInFlight()
	_, ok5 := guard.AcquireInFlight()
	if !ok4 || ok5 {
		t.Fatalf("double release corrupted semaphore: ok4=%v ok5=%v", ok4, ok5)
	}
	r2()
	r3()

	// 2. 分片令牌桶：burst=3 允许连续 3 次，第 4 次拦截；100ms 后补充 1 个令牌恢复放行。
	now := time.Date(2026, 12, 23, 0, 15, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if ok, _ := guard.AllowClient("203.0.113.9", now); !ok {
			t.Fatalf("burst request %d unexpectedly denied", i)
		}
	}
	if ok, retry := guard.AllowClient("203.0.113.9", now); ok || retry < 1 {
		t.Fatalf("expected rate limit after burst, got ok=%v retry=%d", ok, retry)
	}
	// 不同 IP 互不影响。
	if ok, _ := guard.AllowClient("203.0.113.10", now); !ok {
		t.Fatal("other IP was affected by peer limit")
	}
	// 100ms 后以 10 req/s 补充 1 个令牌。
	if ok, _ := guard.AllowClient("203.0.113.9", now.Add(100*time.Millisecond)); !ok {
		t.Fatal("token did not refill after 100ms")
	}
}
