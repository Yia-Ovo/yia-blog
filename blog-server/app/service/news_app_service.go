package service

import (
	appresult "blog-server/app/result"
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

type NewsListCommand struct {
	Category string
	Family   string
	View     string
	Topic    string
	Page     int
}

// NewsAppService 的后台更新与页面访问分离，单进程只启动一个更新循环。
type NewsAppService struct {
	domain     *domainservice.NewsDomainService
	feeds      repo.NewsFeedRepo
	store      repo.NewsSnapshotRepo
	mu         sync.RWMutex
	snapshot   do.NewsSnapshot
	refreshing bool
	startOnce  sync.Once
}

func NewNewsAppService(domain *domainservice.NewsDomainService, feeds repo.NewsFeedRepo, store repo.NewsSnapshotRepo) *NewsAppService {
	states := []do.NewsSourceState{}
	for _, source := range domain.Sources() {
		states = append(states, do.NewsSourceState{ID: source.ID})
	}
	return &NewsAppService{domain: domain, feeds: feeds, store: store, snapshot: do.NewsSnapshot{Version: 1, Sources: states, Items: []do.NewsItem{}}}
}

// Start 在启动读盘后立即更新，之后每小时检查；stop 等待取消完成，不遗留更新任务。
func (s *NewsAppService) Start(parent context.Context) (stop func()) {
	stop = func() {}
	s.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(parent)
		done := make(chan struct{})
		stop = func() { cancel(); <-done }
		go func() {
			defer close(done)
			snapshot, err := s.store.Load(ctx)
			restored, valid := s.domain.RestoreSnapshot(snapshot)
			if err == nil && valid {
				s.mu.Lock()
				s.snapshot = restored
				s.mu.Unlock()
			} else if err != nil || snapshot.Version != 0 {
				logger.Warn("[APP] 技术资讯快照未能读取，等待官方订阅更新")
			}
			s.refresh(ctx)
			ticker := time.NewTicker(consts.NewsRefreshInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.refresh(ctx)
				}
			}
		}()
	})
	return stop
}

func (s *NewsAppService) refresh(ctx context.Context) {
	s.mu.Lock()
	s.refreshing = true
	snapshot := s.snapshot
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.refreshing = false; s.mu.Unlock() }()
	// 复制 slice，避免更新候选改变读者正在读取的旧快照。
	snapshot.Items = append([]do.NewsItem{}, snapshot.Items...)
	snapshot.Sources = append([]do.NewsSourceState{}, snapshot.Sources...)
	for index, source := range s.domain.Sources() {
		if ctx.Err() != nil {
			return
		}
		fetchCtx, cancel := context.WithTimeout(ctx, consts.NewsFetchTimeout)
		entries, err := s.feeds.Fetch(fetchCtx, source)
		cancel()
		items := s.domain.Normalize(source, entries, time.Now())
		if err != nil || len(items) == 0 {
			snapshot.Sources[index].Available = false
			logger.Warn("[APP] 技术资讯来源暂时不可用，保留上次内容", zap.String("source", source.ID))
			continue
		}
		retained := []do.NewsItem{}
		for _, item := range snapshot.Items {
			if item.SourceID != source.ID {
				retained = append(retained, item)
			}
		}
		snapshot.Items = append(retained, items...)
		snapshot.Sources[index] = do.NewsSourceState{ID: source.ID, Available: true, LastSuccess: time.Now().UTC()}
	}
	if ctx.Err() != nil {
		return
	}
	snapshot.CheckedAt = time.Now().UTC()
	if err := s.store.Save(ctx, snapshot); err != nil {
		logger.Warn("[APP] 技术资讯快照保存失败，当前内存内容仍可阅读")
	}
	s.mu.Lock()
	s.snapshot = snapshot
	s.mu.Unlock()
}

func (s *NewsAppService) List(ctx context.Context, command NewsListCommand) (*appresult.NewsListResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	snapshot, refreshing := s.snapshot, s.refreshing
	s.mu.RUnlock()
	page, err := s.domain.Page(snapshot, command.Topic, command.Page, command.View, command.Family, command.Category)
	if err != nil {
		return nil, err
	}
	result := &appresult.NewsListResult{List: []appresult.NewsItemResult{}, Sources: []appresult.NewsSourceResult{}, Total: page.Total, Page: page.Page, Pages: page.Pages, Refreshing: refreshing}
	if !snapshot.CheckedAt.IsZero() {
		checked := snapshot.CheckedAt
		result.CheckedAt = &checked
	}
	for _, item := range page.Items {
		value := appresult.NewsItemFromDO(item)
		value.Kind = s.domain.DiscoveryKind(item)
		value.Family = s.domain.Family(item.SourceID)
		value.Categories = s.domain.Categories(item)
		result.List = append(result.List, value)
	}
	for _, source := range s.domain.Sources() {
		state := do.NewsSourceState{ID: source.ID}
		for _, candidate := range snapshot.Sources {
			if candidate.ID == source.ID {
				state = candidate
				break
			}
		}
		value := appresult.NewsSourceResult{ID: source.ID, Name: source.Name, Topic: source.Topic, Format: source.Format, URL: source.HomeURL, Stale: !state.Available || time.Since(state.LastSuccess) > consts.NewsStaleAfter}
		if !state.LastSuccess.IsZero() {
			success := state.LastSuccess
			value.LastSuccess = &success
		}
		result.Sources = append(result.Sources, value)
	}
	return result, nil
}
