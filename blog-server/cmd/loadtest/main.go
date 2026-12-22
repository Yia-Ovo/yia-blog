// 本机并发压测小工具（零外部依赖）：用于验证限流、并发舱壁、RPS 与真实 P50/P95/P99 延迟。
// 用法示例（在 blog-server/ 目录执行）：
//
//	go run ./cmd/loadtest -url http://127.0.0.1:8081/api/blog/v1/article/listArticle -c 50 -d 5s
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type bizEnvelope struct {
	Code int `json:"code"`
}

func main() {
	targetURL := flag.String("url", "http://127.0.0.1:8081/api/blog/v1/traffic/summary", "target HTTP endpoint")
	concurrency := flag.Int("c", 32, "number of concurrent workers")
	duration := flag.Duration("d", 5*time.Second, "load test duration")
	timeout := flag.Duration("timeout", 5*time.Second, "per-request timeout")
	flag.Parse()

	if *concurrency <= 0 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "concurrency and duration must be positive")
		os.Exit(2)
	}

	transport := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency * 2,
		MaxConnsPerHost:     *concurrency * 2,
		IdleConnTimeout:     30 * time.Second,
	}
	client := &http.Client{Timeout: *timeout, Transport: transport}

	var (
		total    atomic.Int64
		ok200    atomic.Int64
		code429  atomic.Int64
		err5xx   atomic.Int64
		netErr   atomic.Int64
		latMu    sync.Mutex
		latMs    = make([]float64, 0, 4096)
		wg       sync.WaitGroup
		deadline = time.Now().Add(*duration)
	)

	start := time.Now()
	wg.Add(*concurrency)
	for i := 0; i < *concurrency; i++ {
		go func() {
			defer wg.Done()
			localLat := make([]float64, 0, 256)
			for time.Now().Before(deadline) {
				reqStart := time.Now()
				resp, err := client.Get(*targetURL)
				elapsed := float64(time.Since(reqStart).Microseconds()) / 1000.0
				total.Add(1)
				if err != nil {
					netErr.Add(1)
					continue
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()

				status := resp.StatusCode
				var env bizEnvelope
				if json.Unmarshal(body, &env) == nil && env.Code != 0 {
					status = env.Code
				}
				switch {
				case status == 200:
					ok200.Add(1)
				case status == 429:
					code429.Add(1)
				case status >= 500:
					err5xx.Add(1)
				}
				localLat = append(localLat, elapsed)
			}
			latMu.Lock()
			latMs = append(latMs, localLat...)
			latMu.Unlock()
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	sort.Float64s(latMs)

	n := total.Load()
	fmt.Printf("=== Yia-Blog Local Load Test Report ===\n")
	fmt.Printf("Target      : %s\n", *targetURL)
	fmt.Printf("Concurrency : %d | Elapsed: %s\n", *concurrency, elapsed.Round(time.Millisecond))
	fmt.Printf("Total Req   : %d | QPS: %.1f req/s\n", n, float64(n)/elapsed.Seconds())
	fmt.Printf("Results     : 200=%d | 429(RateLimit/Shed)=%d | 5xx=%d | NetErr=%d\n", ok200.Load(), code429.Load(), err5xx.Load(), netErr.Load())
	if len(latMs) > 0 {
		fmt.Printf("Latency(ms) : P50=%.2f | P95=%.2f | P99=%.2f | Max=%.2f\n",
			percentile(latMs, 0.50), percentile(latMs, 0.95), percentile(latMs, 0.99), latMs[len(latMs)-1])
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(float64(len(sorted))*p)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
