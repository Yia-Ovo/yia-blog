package service

import (
	appresult "blog-server/app/result"
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type weatherProviderFake struct {
	locates                   atomic.Int32
	currents                  atomic.Int32
	start                     chan struct{}
	release                   chan struct{}
	fail                      bool
	locateDelay, currentDelay time.Duration
}

func (p *weatherProviderFake) LocateIP(ctx context.Context, _ string) (do.WeatherLocationDO, error) {
	p.locates.Add(1)
	if err := weatherProviderDelay(ctx, p.locateDelay); err != nil {
		return do.WeatherLocationDO{}, err
	}
	return do.WeatherLocationDO{City: "City", Country: "Country", Latitude: 1, Longitude: 2}, nil
}
func (p *weatherProviderFake) Current(ctx context.Context, _ do.WeatherLocationDO) (do.WeatherDO, error) {
	p.currents.Add(1)
	if err := weatherProviderDelay(ctx, p.currentDelay); err != nil {
		return do.WeatherDO{}, err
	}
	if p.start != nil {
		select {
		case p.start <- struct{}{}:
		default:
		}
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return do.WeatherDO{}, ctx.Err()
		}
	}
	if p.fail {
		return do.WeatherDO{}, errors.New("upstream")
	}
	return do.WeatherDO{Temperature: 20, Minimum: 15, Maximum: 25, Code: 0, UpdatedAt: time.Now()}, nil
}

func weatherProviderDelay(ctx context.Context, delay time.Duration) error {
	if delay == 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// 两次各 1.6 秒均未超旧单次 1.8 秒预算，旧总预算却在第二步中途取消。
func TestWeatherAutomaticSlowChainHasEnoughTotalBudget(t *testing.T) {
	p := &weatherProviderFake{locateDelay: 1600 * time.Millisecond, currentDelay: 1600 * time.Millisecond}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	selection, err := s.domain.Select("", "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	oldContext, oldCancel := context.WithTimeout(context.Background(), 2800*time.Millisecond)
	oldResult := s.loadValue(oldContext, selection)
	oldCancel()
	if oldResult.Reason != consts.WeatherDataUnavailable || oldResult.Location == nil || oldResult.Weather != nil {
		t.Fatalf("旧预算未复现定位后天气超时：%+v", oldResult)
	}

	ctx, cancel := context.WithTimeout(context.Background(), consts.WeatherRequestTimeout)
	defer cancel()
	result, err := s.Current(ctx, WeatherCurrentCommand{ClientIP: "8.8.8.8"})
	if err != nil || result.Status != consts.WeatherReady || result.Location.Source != consts.WeatherSourceIP || result.Weather.Temperature != 20 {
		t.Fatalf("慢请求链未恢复：%+v %v", result, err)
	}
	if p.locates.Load() != 2 || p.currents.Load() != 2 {
		t.Fatal("自动模式未串行完成定位和天气查询")
	}
}

type weatherClassifiedFailure struct {
	reason string
	cause  error
}

func (e weatherClassifiedFailure) Error() string                { return e.cause.Error() }
func (e weatherClassifiedFailure) Unwrap() error                { return e.cause }
func (e weatherClassifiedFailure) WeatherFailureReason() string { return e.reason }

func TestWeatherFailureLogsKeepOnlyControlledStageAndReason(t *testing.T) {
	secret := "upstream-secret https://ipwho.is/8.8.8.8?token=private-body"
	for _, tt := range []struct {
		name   string
		err    error
		reason string
	}{
		{"classified", weatherClassifiedFailure{consts.WeatherFailureHTTP429, errors.New(secret)}, consts.WeatherFailureHTTP429},
		{"wrapped", fmt.Errorf("%s: %w", secret, weatherClassifiedFailure{consts.WeatherFailureSchema, errors.New(secret)}), consts.WeatherFailureSchema},
		{"unsafe_classification", weatherClassifiedFailure{secret, errors.New(secret)}, consts.WeatherFailureUnknown},
		{"raw_error", errors.New(secret), consts.WeatherFailureUnknown},
		{"deadline", fmt.Errorf("%s: %w", secret, context.DeadlineExceeded), consts.WeatherFailureTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			core := zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&output), zap.WarnLevel)
			zap.New(core).Warn("[APP] 天气上游暂时不可用", weatherFailureFields(consts.WeatherStageCurrent, tt.err)...)
			for _, sensitive := range []string{"upstream-secret", "https://", "8.8.8.8", "token", "private-body"} {
				if strings.Contains(output.String(), sensitive) {
					t.Fatalf("日志泄露上游细节：%s", output.String())
				}
			}
			var entry map[string]any
			if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
				t.Fatal(err)
			}
			if entry["stage"] != consts.WeatherStageCurrent || entry["reason"] != tt.reason {
				t.Fatalf("日志缺少可诊断分类：%v", entry)
			}
		})
	}
}

func TestWeatherCachePrivateSkipAndResponseIsolation(t *testing.T) {
	p := &weatherProviderFake{}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	result, err := s.Current(context.Background(), WeatherCurrentCommand{ClientIP: "127.0.0.1"})
	if err != nil || result.Reason != consts.WeatherLocationUnavailable || p.locates.Load() != 0 {
		t.Fatal("private IP must not leave server")
	}
	command := WeatherCurrentCommand{ClientIP: "8.8.8.8"}
	first, _ := s.Current(context.Background(), command)
	first.Location.City = "changed"
	first.Weather.Temperature = 999
	second, _ := s.Current(context.Background(), command)
	if second.Location.City == "changed" || second.Weather.Temperature == 999 || p.currents.Load() != 1 || p.locates.Load() != 1 {
		t.Fatal("cache alias or reload")
	}
	for key := range s.cache {
		if key == "ip:8.8.8.8" {
			t.Fatal("plaintext IP in cache key")
		}
	}
}

func TestWeatherConcurrentLoadSurvivesFirstWaiterCancellation(t *testing.T) {
	p := &weatherProviderFake{start: make(chan struct{}, 1), release: make(chan struct{})}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan struct{})
	go func() { defer close(firstDone); _, _ = s.Current(ctx, WeatherCurrentCommand{City: "nanning"}) }()
	<-p.start
	cancel()
	<-firstDone
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.Current(context.Background(), WeatherCurrentCommand{City: "nanning"})
			if err != nil || result.Status != consts.WeatherReady {
				t.Error("shared result failed")
			}
		}()
	}
	close(p.release)
	wg.Wait()
	if p.currents.Load() != 1 {
		t.Fatalf("expected one shared load got %d", p.currents.Load())
	}
}

func TestWeatherNegativeCacheExpiresAndManualSelectionSkipsIP(t *testing.T) {
	p := &weatherProviderFake{fail: true}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	now := time.Now()
	s.now = func() time.Time { return now }
	command := WeatherCurrentCommand{City: "tokyo"}
	for range 2 {
		result, _ := s.Current(context.Background(), command)
		if result.Reason != consts.WeatherDataUnavailable {
			t.Fatal("expected unavailable")
		}
	}
	if p.currents.Load() != 1 || p.locates.Load() != 0 {
		t.Fatal("failure not cached or manual IP requested")
	}
	now = now.Add(consts.WeatherFailureTTL + time.Second)
	p.fail = false
	result, _ := s.Current(context.Background(), command)
	if result.Status != consts.WeatherReady || p.currents.Load() != 2 {
		t.Fatal("negative cache did not expire")
	}
}

func TestWeatherCacheBoundAndLoadBudgets(t *testing.T) {
	p := &weatherProviderFake{}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	now := time.Now()
	s.now = func() time.Time { return now }
	// 已有缓存不能无限扩张，新键加载只淘汰一条最早到期项。
	for i := range consts.WeatherCacheEntries {
		s.cache[fmt.Sprint(i)] = weatherCacheEntry{expires: now.Add(time.Hour)}
	}
	_, _ = s.Current(context.Background(), WeatherCurrentCommand{City: "tokyo"})
	if len(s.cache) != consts.WeatherCacheEntries {
		t.Fatal("cache capacity exceeded")
	}
	s.minuteLoads = weatherLoadTimes(consts.WeatherLoadsPerMinute, now)
	result, _ := s.Current(context.Background(), WeatherCurrentCommand{City: "hanoi"})
	if result.Reason != consts.WeatherBusy {
		t.Fatal("minute budget not applied")
	}
	now = now.Add(time.Minute)
	s.dayIPLoads = weatherLoadTimes(consts.WeatherIPLoadsPerDay, now)
	result, _ = s.Current(context.Background(), WeatherCurrentCommand{ClientIP: "8.8.8.8"})
	if result.Reason != consts.WeatherBusy || p.locates.Load() != 0 {
		t.Fatal("daily IP budget not applied")
	}
	result, _ = s.Current(context.Background(), WeatherCurrentCommand{City: "hanoi"})
	if result.Status != consts.WeatherReady {
		t.Fatal("IP budget should not block manual weather")
	}
}

// TestWeatherFlightCapacity 不同城市并发请求也不能突破总上游并发数。
func TestWeatherFlightCapacity(t *testing.T) {
	p := &weatherProviderFake{start: make(chan struct{}, 16), release: make(chan struct{})}
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
	cities := []string{"nanning", "beijing", "shanghai", "guangzhou", "chengdu", "tokyo", "hanoi", "london"}
	var wg sync.WaitGroup
	for _, city := range cities {
		wg.Add(1)
		go func(city string) {
			defer wg.Done()
			_, _ = s.Current(context.Background(), WeatherCurrentCommand{City: city})
		}(city)
		<-p.start
	}
	value, _ := s.Current(context.Background(), WeatherCurrentCommand{City: "new-york"})
	if value.Reason != consts.WeatherBusy || p.currents.Load() != 8 {
		t.Fatal("flight limit not enforced")
	}
	close(p.release)
	wg.Wait()
}

func TestWeatherTotalDailyBudgetAlsoAppliesToManualCity(t *testing.T) {
	s := NewWeatherAppService(domainservice.NewWeatherDomainService(), &weatherProviderFake{})
	now := time.Now()
	s.now = func() time.Time { return now }
	s.dayLoads = weatherLoadTimes(consts.WeatherTotalLoadsPerDay-1, now)
	s.dayLoads = append([]time.Time{now.Add(-23 * time.Hour)}, s.dayLoads...)
	value, _ := s.Current(context.Background(), WeatherCurrentCommand{City: "tokyo"})
	if value.Reason != consts.WeatherBusy {
		t.Fatal("total daily budget not applied")
	}
	s.now = func() time.Time { return now.Add(time.Hour) }
	value, _ = s.Current(context.Background(), WeatherCurrentCommand{City: "tokyo"})
	if value.Status != consts.WeatherReady {
		t.Fatal("expired first load should release one total-budget slot")
	}
	value, _ = s.Current(context.Background(), WeatherCurrentCommand{City: "hanoi"})
	if value.Reason != consts.WeatherBusy {
		t.Fatal("recent manual loads disappeared at the daily boundary")
	}
}

// TestWeatherBudgetsDoNotResetRecentLoads 旧窗口起点过期不能清空窗口末尾的加载。
func TestWeatherBudgetsDoNotResetRecentLoads(t *testing.T) {
	for _, window := range []time.Duration{time.Minute, 24 * time.Hour} {
		t.Run(window.String(), func(t *testing.T) {
			p := &weatherProviderFake{}
			s := NewWeatherAppService(domainservice.NewWeatherDomainService(), p)
			base := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
			now := base
			s.now = func() time.Time { return now }
			request := func(index int) *appresult.WeatherCurrentResult {
				t.Helper()
				value, err := s.Current(context.Background(), WeatherCurrentCommand{ClientIP: fmt.Sprintf("8.8.%d.%d", index/256, index%256)})
				if err != nil {
					t.Fatal(err)
				}
				return value
			}
			limit := consts.WeatherLoadsPerMinute
			if window == 24*time.Hour {
				limit = consts.WeatherIPLoadsPerDay
			}
			if request(0).Status != consts.WeatherReady {
				t.Fatal("initial load failed")
			}
			for index := 1; index < limit; index++ {
				now = base.Add(window - time.Second)
				if window == 24*time.Hour {
					// 最后一个小时分散发起，避免先撞到分钟上限。
					now = base.Add(23*time.Hour + time.Duration(index/consts.WeatherLoadsPerMinute)*time.Minute)
				}
				if request(index).Status != consts.WeatherReady {
					t.Fatalf("load %d unexpectedly blocked", index)
				}
			}
			now = base.Add(window)
			if request(limit).Status != consts.WeatherReady {
				t.Fatal("expired first load should release one slot")
			}
			if request(limit+1).Reason != consts.WeatherBusy {
				t.Fatal("recent loads disappeared at the old fixed-window boundary")
			}
			if request(limit).Status != consts.WeatherReady || int(p.locates.Load()) != limit+1 {
				t.Fatal("cache hits should remain available without consuming another slot")
			}
		})
	}
}

func weatherLoadTimes(count int, at time.Time) []time.Time {
	loads := make([]time.Time, count)
	for index := range loads {
		loads[index] = at
	}
	return loads
}
