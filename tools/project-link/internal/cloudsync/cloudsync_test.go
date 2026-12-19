package cloudsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPullAndBuildSessionStartContextIdempotent(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".private"), 0o700); err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != cloudSyncPath || r.Header.Get("Authorization") != "Bearer dev-token-123" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp := SyncResp{LatestAt: t1.Format(time.RFC3339Nano)}
		if req.After == "" {
			resp.Conversations = []SyncConversation{{
				ID: "c1", Title: "公考刷题", ModelKey: "cc", UpdateAt: t1,
				Messages: []SyncMessage{
					{ID: "m1", Role: "user", Content: "第 87 题选 A", CreateAt: t1.Add(-time.Minute)},
					{ID: "m2", Role: "assistant", ModelKey: "cc", Content: "正确，下一题第 88 题", CreateAt: t1},
				},
			}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "OK", "data": resp})
	}))
	defer srv.Close()

	res1, err := Pull(context.Background(), srv.URL, "dev-token-123", ws, srv.Client())
	if err != nil {
		t.Fatalf("first pull failed: %v", err)
	}
	if res1.NewMessages != 2 || res1.Conversations != 1 {
		t.Fatalf("unexpected pull result: %+v", res1)
	}

	// Second pull with updated cursor should produce 0 duplicates
	res2, err := Pull(context.Background(), srv.URL, "dev-token-123", ws, srv.Client())
	if err != nil {
		t.Fatalf("second pull failed: %v", err)
	}
	if res2.NewMessages != 0 || calls != 2 {
		t.Fatalf("expected 0 duplicate messages on second pull: %+v (calls=%d)", res2, calls)
	}

	injected := BuildSessionStartContext(ws)
	if !strings.Contains(injected, "第 87 题选 A") || !strings.Contains(injected, "正确，下一题第 88 题") {
		t.Fatalf("unexpected injected context: %q", injected)
	}
}
