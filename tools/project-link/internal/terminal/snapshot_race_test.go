package terminal

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type pausedHeaders struct {
	*httptest.ResponseRecorder
	entered, release chan struct{}
	once             sync.Once
	flushes          int
	cancel           context.CancelFunc
}

func (w *pausedHeaders) WriteHeader(code int) {
	w.once.Do(func() { close(w.entered); <-w.release })
	w.ResponseRecorder.WriteHeader(code)
}
func (w *pausedHeaders) Flush() {
	w.flushes++
	if w.flushes == 2 {
		w.cancel()
	}
	w.ResponseRecorder.Flush()
}

func TestSnapshotAndSubscriptionExcludeOverlappingDelta(t *testing.T) {
	h, err := NewHub(HubConfig{StateDir: t.TempDir(), Binding: testBinding()})
	if err != nil {
		t.Fatal(err)
	}
	h.secret = "snapshot-test-secret"
	h.PublishTurnStarted("terminal", "req_snapshot_test_01", 1, 1, "question")
	h.PublishDelta("req_snapshot_test_01", "base")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &pausedHeaders{ResponseRecorder: httptest.NewRecorder(), entered: make(chan struct{}), release: make(chan struct{}), cancel: cancel}
	r := httptest.NewRequest("GET", "/events", nil).WithContext(ctx)
	r.Header.Set(headerSecret, h.secret)
	done := make(chan struct{})
	go func() { h.handleEvents(w, r); close(done) }()
	select {
	case <-w.entered:
	case <-time.After(time.Second):
		t.Fatal("subscription did not start")
	}
	h.PublishDelta("req_snapshot_test_01", "_tail")
	close(w.release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream did not finish")
	}
	body := w.Body.String()
	if strings.Contains(body, `"live_answer":"base_tail"`) {
		t.Fatal("snapshot overlaps queued delta")
	}
	if !strings.Contains(body, `"live_answer":"base"`) || strings.Count(body, `"delta":"_tail"`) != 1 {
		t.Fatalf("missing unique stream boundary: %s", body)
	}
}
