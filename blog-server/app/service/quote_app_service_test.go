package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type quoteProviderFake struct {
	mu          sync.Mutex
	dailyCalls  atomic.Int32
	randomCalls atomic.Int32
	start       chan struct{}
	release     chan struct{}
	fail        bool
	quote       *do.QuoteDO
	lastDate    string
	lastExclude string
}

func (p *quoteProviderFake) setFail(fail bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = fail
}

func (p *quoteProviderFake) setQuote(q *do.QuoteDO) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.quote = q
}

func (p *quoteProviderFake) FetchDaily(ctx context.Context, date string) (*do.QuoteDO, error) {
	p.dailyCalls.Add(1)
	p.mu.Lock()
	p.lastDate = date
	p.mu.Unlock()
	return p.respond(ctx, date)
}

func (p *quoteProviderFake) FetchRandom(ctx context.Context, exclude string) (*do.QuoteDO, error) {
	p.randomCalls.Add(1)
	p.mu.Lock()
	p.lastExclude = exclude
	p.mu.Unlock()
	return p.respond(ctx, "random")
}

func (p *quoteProviderFake) respond(ctx context.Context, tag string) (*do.QuoteDO, error) {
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
			return nil, ctx.Err()
		}
	}
	p.mu.Lock()
	fail := p.fail
	custom := p.quote
	p.mu.Unlock()
	if fail {
		return nil, errors.New("upstream unavailable")
	}
	if custom != nil {
		copied := *custom
		return &copied, nil
	}
	return &do.QuoteDO{
		ID:        "q-" + tag,
		Text:      "Simplicity is prerequisite for reliability.",
		Author:    "Edsger W. Dijkstra",
		Source:    "EWD498",
		SourceURL: "https://example.com/quotes/" + tag,
		Category:  "engineering",
		Lang:      "en",
		FetchedAt: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC),
	}, nil
}

func newTestClock(initial time.Time) (func() time.Time, func(time.Duration)) {
	var current atomic.Int64
	current.Store(initial.UnixNano())
	now := func() time.Time {
		return time.Unix(0, current.Load()).UTC()
	}
	advance := func(d time.Duration) {
		current.Add(int64(d))
	}
	return now, advance
}

func TestQuoteAppServiceDailyCacheHitAndResponseIsolation(t *testing.T) {
	p := &quoteProviderFake{}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)
	now, _ := newTestClock(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	s.now = now

	first, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.Status != consts.QuoteReady || first.Stale || first.Quote == nil {
		t.Fatalf("unexpected first response: %+v", first)
	}

	// 修改返回对象不应污染进程内缓存。
	originalText := first.Quote.Text
	first.Quote.Text = "mutated-by-caller"

	second, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if second.Status != consts.QuoteReady || second.Stale || second.Quote == nil {
		t.Fatalf("unexpected second response: %+v", second)
	}
	if second.Quote.Text != originalText {
		t.Fatalf("cache response aliased: got %q want %q", second.Quote.Text, originalText)
	}
	if p.dailyCalls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", p.dailyCalls.Load())
	}
}

func TestQuoteAppServiceDailySingleflightAndFirstWaiterCancel(t *testing.T) {
	p := &quoteProviderFake{
		start:   make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)
	now, _ := newTestClock(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	s.now = now

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstDone := make(chan struct{})
	var firstStatus, firstReason string
	go func() {
		defer close(firstDone)
		res, err := s.Daily(firstCtx, QuoteDailyCommand{Date: "2026-12-04"})
		if err == nil && res != nil {
			firstStatus = res.Status
			firstReason = res.Reason
		}
	}()

	<-p.start
	cancelFirst()
	<-firstDone
	if firstStatus != consts.QuoteUnavailable || firstReason != consts.QuoteReasonBusy {
		t.Fatalf("canceled waiter expected busy degradation, got status=%q reason=%q", firstStatus, firstReason)
	}

	const waiters = 10
	var wg sync.WaitGroup
	errs := make(chan error, waiters)
	for range waiters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
			if err != nil {
				errs <- err
				return
			}
			if res.Status != consts.QuoteReady || res.Stale || res.Quote == nil {
				errs <- fmt.Errorf("unexpected shared result: %+v", res)
			}
		}()
	}

	close(p.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if p.dailyCalls.Load() != 1 {
		t.Fatalf("expected singleflight to deduplicate into 1 call, got %d", p.dailyCalls.Load())
	}
}

func TestQuoteAppServiceDailyStaleFallbackAndRecovery(t *testing.T) {
	p := &quoteProviderFake{}
	p.setQuote(&do.QuoteDO{
		ID:        "q-v1",
		Text:      "First quote version.",
		Author:    "Ada",
		Lang:      "en",
		FetchedAt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC),
	})
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 5*time.Minute)
	now, advance := newTestClock(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	s.now = now

	fresh, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil || fresh.Status != consts.QuoteReady || fresh.Stale || fresh.Quote == nil || fresh.Quote.ID != "q-v1" {
		t.Fatalf("unexpected fresh result: %+v err=%v", fresh, err)
	}

	// 缓存过期且上游异常时，必须回退旧有效条目并标记 stale=true。
	advance(6 * time.Minute)
	p.setFail(true)

	stale, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil {
		t.Fatalf("unexpected error on stale fallback: %v", err)
	}
	if stale.Status != consts.QuoteReady || !stale.Stale || stale.Reason != "" || stale.Quote == nil || stale.Quote.ID != "q-v1" {
		t.Fatalf("expected stale ready fallback, got %+v", stale)
	}
	if p.dailyCalls.Load() != 2 {
		t.Fatalf("expected 2 upstream calls after expiry, got %d", p.dailyCalls.Load())
	}

	// 退避窗口结束后上游恢复，应刷新为新数据且 stale=false。
	advance(consts.QuoteFailureTTL + time.Second)
	p.setFail(false)
	p.setQuote(&do.QuoteDO{
		ID:        "q-v2",
		Text:      "Recovered quote version.",
		Author:    "Grace",
		Lang:      "en",
		FetchedAt: time.Date(2026, 12, 4, 9, 10, 0, 0, time.UTC),
	})

	recovered, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil {
		t.Fatalf("unexpected error on recovery: %v", err)
	}
	if recovered.Status != consts.QuoteReady || recovered.Stale || recovered.Quote == nil || recovered.Quote.ID != "q-v2" {
		t.Fatalf("expected fresh recovered quote, got %+v", recovered)
	}
	if p.dailyCalls.Load() != 3 {
		t.Fatalf("expected 3 upstream calls after recovery, got %d", p.dailyCalls.Load())
	}
}

func TestQuoteAppServiceDailyNegativeCacheOnColdFailure(t *testing.T) {
	p := &quoteProviderFake{fail: true}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)
	now, advance := newTestClock(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	s.now = now

	for range 2 {
		res, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Status != consts.QuoteUnavailable || res.Stale || res.Quote != nil || res.Reason != consts.QuoteReasonUnavailable {
			t.Fatalf("expected unavailable degradation, got %+v", res)
		}
	}
	if p.dailyCalls.Load() != 1 {
		t.Fatalf("expected negative cache to suppress duplicate call, got %d", p.dailyCalls.Load())
	}

	advance(consts.QuoteFailureTTL + time.Second)
	p.setFail(false)
	res, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil || res.Status != consts.QuoteReady || res.Quote == nil {
		t.Fatalf("expected recovery after failure TTL, got %+v err=%v", res, err)
	}
	if p.dailyCalls.Load() != 2 {
		t.Fatalf("expected 2 upstream calls, got %d", p.dailyCalls.Load())
	}
}

func TestQuoteAppServiceDailySanitizeFailureDegrades(t *testing.T) {
	p := &quoteProviderFake{}
	p.setQuote(&do.QuoteDO{ID: "q-empty", Text: "   ", Lang: "en"})
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)
	now, _ := newTestClock(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	s.now = now

	res, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
	if err != nil {
		t.Fatalf("sanitize failure must degrade without error, got %v", err)
	}
	if res.Status != consts.QuoteUnavailable || res.Reason != consts.QuoteReasonUnavailable {
		t.Fatalf("expected unavailable degradation on invalid quote, got %+v", res)
	}
}

func TestQuoteAppServiceDailyCacheBoundAndFlightCapacity(t *testing.T) {
	p := &quoteProviderFake{
		start:   make(chan struct{}, consts.QuoteMaxFlights+2),
		release: make(chan struct{}),
	}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)
	base := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	now, _ := newTestClock(base)
	s.now = now

	// 预先填满缓存，验证新键写入不会突破上限。
	for i := range consts.QuoteCacheEntries {
		s.cache[fmt.Sprintf("seed-%d", i)] = quoteCacheEntry{
			expires: base.Add(time.Hour + time.Duration(i)*time.Second),
		}
	}

	var wg sync.WaitGroup
	for i := range consts.QuoteMaxFlights {
		date := base.AddDate(0, 0, -i).Format("2006-01-02")
		wg.Add(1)
		go func(d string) {
			defer wg.Done()
			_, _ = s.Daily(context.Background(), QuoteDailyCommand{Date: d})
		}(date)
		<-p.start
	}

	overflowDate := base.AddDate(0, 0, -(consts.QuoteMaxFlights + 1)).Format("2006-01-02")
	busyResp, err := s.Daily(context.Background(), QuoteDailyCommand{Date: overflowDate})
	if err != nil {
		t.Fatalf("unexpected error on busy guard: %v", err)
	}
	if busyResp.Status != consts.QuoteUnavailable || busyResp.Reason != consts.QuoteReasonBusy {
		t.Fatalf("expected busy when flights are full, got %+v", busyResp)
	}
	if int(p.dailyCalls.Load()) != consts.QuoteMaxFlights {
		t.Fatalf("expected %d in-flight upstream calls, got %d", consts.QuoteMaxFlights, p.dailyCalls.Load())
	}

	close(p.release)
	wg.Wait()

	s.mu.Lock()
	cacheSize := len(s.cache)
	flightSize := len(s.flights)
	s.mu.Unlock()
	if cacheSize > consts.QuoteCacheEntries {
		t.Fatalf("cache bound exceeded: got %d max %d", cacheSize, consts.QuoteCacheEntries)
	}
	if flightSize != 0 {
		t.Fatalf("expected all flights cleaned up, remaining %d", flightSize)
	}
}

func TestQuoteAppServiceDisabledAndNilProvider(t *testing.T) {
	base := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		enabled  bool
		provider *quoteProviderFake
	}{
		{"disabled_with_provider", false, &quoteProviderFake{}},
		{"enabled_with_nil_provider", true, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var svc *QuoteAppService
			if tc.provider == nil {
				svc = NewQuoteAppService(domainservice.NewQuoteDomainService(), nil, tc.enabled, 10*time.Minute)
			} else {
				svc = NewQuoteAppService(domainservice.NewQuoteDomainService(), tc.provider, tc.enabled, 10*time.Minute)
			}
			now, _ := newTestClock(base)
			svc.now = now

			dailyRes, err := svc.Daily(context.Background(), QuoteDailyCommand{Date: "2026-12-04"})
			if err != nil || dailyRes.Status != consts.QuoteUnavailable || dailyRes.Reason != consts.QuoteReasonDisabled {
				t.Fatalf("daily disabled mismatch: %+v err=%v", dailyRes, err)
			}
			randomRes, err := svc.Random(context.Background(), QuoteRandomCommand{Exclude: "q-1"})
			if err != nil || randomRes.Status != consts.QuoteUnavailable || randomRes.Reason != consts.QuoteReasonDisabled {
				t.Fatalf("random disabled mismatch: %+v err=%v", randomRes, err)
			}
			if tc.provider != nil && (tc.provider.dailyCalls.Load() != 0 || tc.provider.randomCalls.Load() != 0) {
				t.Fatal("disabled service must not call provider")
			}
		})
	}
}

func TestQuoteAppServiceDailyInvalidDateReturnsError(t *testing.T) {
	p := &quoteProviderFake{}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)

	res, err := s.Daily(context.Background(), QuoteDailyCommand{Date: "not-a-date"})
	if err == nil || res != nil {
		t.Fatalf("expected validation error for invalid date, got res=%+v err=%v", res, err)
	}
	if p.dailyCalls.Load() != 0 {
		t.Fatal("invalid date must not invoke provider")
	}
}

func TestQuoteAppServiceRandomSuccessFailureAndBusyGuard(t *testing.T) {
	p := &quoteProviderFake{}
	s := NewQuoteAppService(domainservice.NewQuoteDomainService(), p, true, 10*time.Minute)

	res, err := s.Random(context.Background(), QuoteRandomCommand{Exclude: "q-prev"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Status != consts.QuoteReady || res.Stale || res.Quote == nil {
		t.Fatalf("unexpected random result: %+v", res)
	}
	p.mu.Lock()
	gotExclude := p.lastExclude
	p.mu.Unlock()
	if gotExclude != "q-prev" {
		t.Fatalf("expected exclude forwarded to provider, got %q", gotExclude)
	}

	// 上游异常与清洗失败均应降级返回，不返回错误。
	p.setFail(true)
	failRes, err := s.Random(context.Background(), QuoteRandomCommand{})
	if err != nil || failRes.Status != consts.QuoteUnavailable || failRes.Reason != consts.QuoteReasonUnavailable {
		t.Fatalf("expected unavailable degradation on random failure, got %+v err=%v", failRes, err)
	}

	p.setFail(false)
	p.setQuote(&do.QuoteDO{ID: "q-bad", Text: "   ", Lang: "en"})
	badRes, err := s.Random(context.Background(), QuoteRandomCommand{})
	if err != nil || badRes.Status != consts.QuoteUnavailable || badRes.Reason != consts.QuoteReasonUnavailable {
		t.Fatalf("expected unavailable degradation on random sanitize failure, got %+v err=%v", badRes, err)
	}

	// 占满所有并发槽位后，新请求应立即返回 busy，释放后恢复正常。
	busyProvider := &quoteProviderFake{
		start:   make(chan struct{}, consts.QuoteMaxFlights+2),
		release: make(chan struct{}),
	}
	busySvc := NewQuoteAppService(domainservice.NewQuoteDomainService(), busyProvider, true, 10*time.Minute)

	var wg sync.WaitGroup
	for range consts.QuoteMaxFlights {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = busySvc.Random(context.Background(), QuoteRandomCommand{})
		}()
		<-busyProvider.start
	}

	busyRes, err := busySvc.Random(context.Background(), QuoteRandomCommand{})
	if err != nil || busyRes.Status != consts.QuoteUnavailable || busyRes.Reason != consts.QuoteReasonBusy {
		t.Fatalf("expected busy when random semaphore is full, got %+v err=%v", busyRes, err)
	}

	close(busyProvider.release)
	wg.Wait()

	afterRes, err := busySvc.Random(context.Background(), QuoteRandomCommand{})
	if err != nil || afterRes.Status != consts.QuoteReady || afterRes.Quote == nil {
		t.Fatalf("expected semaphore released after waiters finish, got %+v err=%v", afterRes, err)
	}
}
