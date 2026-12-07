package service

import (
	"blog-server/common/consts"
	"blog-server/common/utils/logger"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

// QuoteDailyCommand 每日一言应用层入参。
type QuoteDailyCommand struct {
	Date string
}

// QuoteRandomCommand 随机一言应用层入参。
type QuoteRandomCommand struct {
	Exclude string
}

// QuoteResult 表示应用层的查询与缓存结果；HTTP 响应转换由 Handler 负责。
type QuoteResult struct {
	Status string
	Stale  bool
	Quote  *do.QuoteDO
	Reason string
}

type quoteCacheEntry struct {
	value   QuoteResult
	expires time.Time
}

type quoteFlight struct {
	done  chan struct{}
	value QuoteResult
}

// QuoteAppService 编排每日一言与随机一言用例：
// 每日一言采用进程内有界缓存、并发合并与过期兜底，随机一言通过信号量限制并发；
// 外部服务异常时返回降级响应，不影响首页其他接口。
type QuoteAppService struct {
	domain   *domainservice.QuoteDomainService
	provider repo.QuoteProvider
	enabled  bool
	cacheTTL time.Duration
	mu       sync.Mutex
	cache    map[string]quoteCacheEntry
	flights  map[string]*quoteFlight
	sem      chan struct{}
	now      func() time.Time
}

// NewQuoteAppService 创建一言应用服务；cacheTTL 非正数时回退到默认缓存时长。
func NewQuoteAppService(domain *domainservice.QuoteDomainService, provider repo.QuoteProvider, enabled bool, cacheTTL time.Duration) *QuoteAppService {
	if domain == nil {
		domain = domainservice.NewQuoteDomainService()
	}
	if cacheTTL <= 0 {
		cacheTTL = consts.QuoteCacheTTL
	}
	return &QuoteAppService{
		domain:   domain,
		provider: provider,
		enabled:  enabled,
		cacheTTL: cacheTTL,
		cache:    make(map[string]quoteCacheEntry),
		flights:  make(map[string]*quoteFlight),
		sem:      make(chan struct{}, consts.QuoteMaxFlights),
		now:      time.Now,
	}
}

// Daily 获取每日一言，支持进程内有界缓存、同键并发合并及上游失败时的旧值降级。
func (s *QuoteAppService) Daily(ctx context.Context, cmd QuoteDailyCommand) (*QuoteResult, error) {
	now := s.currentTime()
	query, err := s.domain.PrepareDaily(cmd.Date, now)
	if err != nil {
		return nil, err
	}
	if !s.enabled || s.provider == nil {
		value := quoteUnavailable(consts.QuoteReasonDisabled)
		return &value, nil
	}

	key := query.Date
	s.mu.Lock()
	now = s.currentTime()
	var stale *QuoteResult
	if entry, ok := s.cache[key]; ok {
		if now.Before(entry.expires) {
			value := cloneQuoteResult(entry.value)
			s.mu.Unlock()
			return &value, nil
		}
		// 仅保留曾成功加载的条目供本次回源失败时降级，过期的负缓存直接清理。
		if entry.value.Status == consts.QuoteReady && entry.value.Quote != nil {
			copied := cloneQuoteResult(entry.value)
			stale = &copied
		} else {
			delete(s.cache, key)
		}
	}

	flight, exists := s.flights[key]
	if !exists {
		if len(s.flights) >= consts.QuoteMaxFlights {
			s.mu.Unlock()
			value := quoteUnavailable(consts.QuoteReasonBusy)
			return &value, nil
		}
		flight = &quoteFlight{done: make(chan struct{})}
		s.flights[key] = flight
		// 使用独立有界超时 context 发起回源，避免单个客户端取消中断同键其他等待者。
		go s.loadDaily(key, query.Date, stale, flight)
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		value := quoteUnavailable(consts.QuoteReasonBusy)
		return &value, nil
	case <-flight.done:
		value := cloneQuoteResult(flight.value)
		return &value, nil
	}
}

// Random 获取随机一言，通过非阻塞信号量限制上游并发数并在异常时降级。
func (s *QuoteAppService) Random(ctx context.Context, cmd QuoteRandomCommand) (*QuoteResult, error) {
	query, err := s.domain.PrepareRandom(cmd.Exclude)
	if err != nil {
		return nil, err
	}
	if !s.enabled || s.provider == nil {
		value := quoteUnavailable(consts.QuoteReasonDisabled)
		return &value, nil
	}

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	default:
		value := quoteUnavailable(consts.QuoteReasonBusy)
		return &value, nil
	}

	raw, err := s.provider.FetchRandom(ctx, query.Exclude)
	if err != nil {
		logger.Warn("[APP] 随机一言上游暂时不可用", zap.Error(err))
		value := quoteUnavailable(consts.QuoteReasonUnavailable)
		return &value, nil
	}
	clean, err := s.domain.SanitizeQuote(raw)
	if err != nil || clean == nil {
		logger.Warn("[APP] 随机一言数据清洗失败", zap.Error(err))
		value := quoteUnavailable(consts.QuoteReasonUnavailable)
		return &value, nil
	}
	value := QuoteResult{
		Status: consts.QuoteReady,
		Stale:  false,
		Quote:  clean,
	}
	return &value, nil
}

func (s *QuoteAppService) loadDaily(key, date string, stale *QuoteResult, flight *quoteFlight) {
	ctx, cancel := context.WithTimeout(context.Background(), consts.QuoteLoadTimeout)
	defer cancel()

	value := quoteUnavailable(consts.QuoteReasonUnavailable)
	ttl := consts.QuoteFailureTTL
	succeeded := false

	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !succeeded && stale != nil && stale.Status == consts.QuoteReady && stale.Quote != nil {
			fallback := cloneQuoteResult(*stale)
			fallback.Status = consts.QuoteReady
			fallback.Stale = true
			fallback.Reason = ""
			value = fallback
		}
		now := s.currentTime()
		s.evictCacheLocked(now, key)
		s.cache[key] = quoteCacheEntry{
			value:   cloneQuoteResult(value),
			expires: now.Add(ttl),
		}
		flight.value = cloneQuoteResult(value)
		delete(s.flights, key)
		close(flight.done)
	}()

	raw, err := s.provider.FetchDaily(ctx, date)
	if err != nil {
		logger.Warn("[APP] 每日一言上游暂时不可用", zap.String("date", date), zap.Error(err))
		return
	}
	clean, err := s.domain.SanitizeQuote(raw)
	if err != nil || clean == nil {
		logger.Warn("[APP] 每日一言数据清洗失败", zap.String("date", date), zap.Error(err))
		return
	}
	value = QuoteResult{
		Status: consts.QuoteReady,
		Stale:  false,
		Quote:  clean,
	}
	ttl = s.cacheTTL
	succeeded = true
}

// evictCacheLocked 在持锁状态下清理过期负缓存，并在即将超出容量上限时淘汰最早到期条目。
func (s *QuoteAppService) evictCacheLocked(now time.Time, incomingKey string) {
	for entryKey, entry := range s.cache {
		if !now.Before(entry.expires) && entry.value.Status != consts.QuoteReady {
			delete(s.cache, entryKey)
		}
	}
	if _, exists := s.cache[incomingKey]; exists || len(s.cache) < consts.QuoteCacheEntries {
		return
	}
	var oldestKey string
	var oldestExpiry time.Time
	for entryKey, entry := range s.cache {
		if oldestKey == "" || entry.expires.Before(oldestExpiry) {
			oldestKey = entryKey
			oldestExpiry = entry.expires
		}
	}
	if oldestKey != "" {
		delete(s.cache, oldestKey)
	}
}

func (s *QuoteAppService) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func quoteUnavailable(reason string) QuoteResult {
	return QuoteResult{
		Status: consts.QuoteUnavailable,
		Stale:  false,
		Reason: reason,
	}
}

func cloneQuoteResult(value QuoteResult) QuoteResult {
	if value.Quote != nil {
		item := *value.Quote
		value.Quote = &item
	}
	return value
}
