package service

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type newsMemoryStore struct {
	snapshot do.NewsSnapshot
	mu       sync.Mutex
}

func (s *newsMemoryStore) Load(context.Context) (do.NewsSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, nil
}
func (s *newsMemoryStore) Save(_ context.Context, v do.NewsSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot = v
	return nil
}

type newsFakeFeed struct {
	fail  bool
	calls int
	block bool
	mu    sync.Mutex
}

func (f *newsFakeFeed) Fetch(ctx context.Context, s do.NewsSource) ([]do.NewsFeedEntry, error) {
	f.mu.Lock()
	f.calls++
	fail, block := f.fail, f.block
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if fail {
		return nil, errors.New("upstream")
	}
	if s.ID != "go-blog" {
		return nil, errors.New("unavailable")
	}
	return []do.NewsFeedEntry{{Title: "Go Update", URL: "https://go.dev/blog/update", Summary: "Official news", PublishedAt: time.Now().Add(-time.Hour)}}, nil
}
func TestNewsFailurePreservesSnapshotAndReadersDoNotFetch(t *testing.T) {
	feeds := &newsFakeFeed{}
	store := &newsMemoryStore{}
	app := NewNewsAppService(domainservice.NewNewsDomainService(), feeds, store)
	app.refresh(context.Background())
	first, err := app.List(context.Background(), NewsListCommand{Page: 1})
	if err != nil || first.Total != 1 || first.Sources[0].Stale {
		t.Fatalf("first=%+v %v", first, err)
	}
	feeds.fail = true
	app.refresh(context.Background())
	second, err := app.List(context.Background(), NewsListCommand{Page: 1})
	if err != nil || second.Total != 1 || !second.Sources[0].Stale || *second.Sources[0].LastSuccess != *first.Sources[0].LastSuccess {
		t.Fatalf("failed refresh lost prior content: %+v %v", second, err)
	}
	before := feeds.calls
	for i := 0; i < 50; i++ {
		if _, err := app.List(context.Background(), NewsListCommand{Page: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if feeds.calls != before {
		t.Fatal("visitors caused upstream fetches")
	}
}
func TestNewsRestartLoadsSnapshotAndStopsFetch(t *testing.T) {
	original := NewNewsAppService(domainservice.NewNewsDomainService(), &newsFakeFeed{}, &newsMemoryStore{})
	original.refresh(context.Background())
	legacy := original.snapshot
	legacy.Sources = legacy.Sources[:4]
	store := &newsMemoryStore{snapshot: legacy}
	feeds := &newsFakeFeed{block: true}
	app := NewNewsAppService(domainservice.NewNewsDomainService(), feeds, store)
	stop := app.Start(context.Background())
	deadline := time.Now().Add(2 * time.Second)
	for {
		feeds.mu.Lock()
		called := feeds.calls
		feeds.mu.Unlock()
		if called > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("startup did not fetch")
		}
		time.Sleep(time.Millisecond)
	}
	value, err := app.List(context.Background(), NewsListCommand{Page: 1})
	if err != nil || value.Total != 1 {
		t.Fatal("restart snapshot not loaded", value, err)
	}
	app.Start(context.Background())()
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel fetch")
	}
	feeds.mu.Lock()
	defer feeds.mu.Unlock()
	if feeds.calls != 1 {
		t.Fatal("duplicate startup", feeds.calls)
	}
}
