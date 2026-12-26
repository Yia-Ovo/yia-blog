package cloudsync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPullOpaqueCursorAdvancesAcrossEqualConversationTimestamps(t *testing.T) {
	ws := metadataWorkspace(t)
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	stamp := at.Format(time.RFC3339Nano)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		calls++
		previous := ""
		if calls > 1 {
			previous = fmt.Sprintf("opaque:%d/same-time", calls-1)
		}
		if req.Cursor != previous || (calls > 1 && req.After != stamp) {
			http.Error(w, "client did not forward opaque cursor and legacy timestamp", http.StatusBadRequest)
			return
		}
		id := fmt.Sprintf("conversation-%d", calls)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{Cursor: fmt.Sprintf("opaque:%d/same-time", calls), LatestAt: stamp, HasMore: calls < 3, MetadataComplete: true, ProjectMemory: "同时间分页记忆", LearningRecords: []SyncLearningRecord{{ID: "learning_record_0001", Question: "问题", Correction: "分页当前订正", UpdatedAt: at}}, Conversations: []SyncConversation{{ID: id, UpdateAt: at, Messages: []SyncMessage{{ID: id + "-u", Role: "user", Content: id, CreateAt: at}}}}}})
	}))
	defer srv.Close()
	result, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || calls != 3 || result.NewMessages != 3 || result.HasMore || result.Cursor != "opaque:3/same-time" {
		t.Fatalf("equal timestamp pages were skipped: %+v calls=%d %v", result, calls, err)
	}
	cursor := loadCursor(filepath.Join(syncDir(ws), CursorFileName))
	if cursor.Version != 1 || cursor.Cursor != "opaque:3/same-time" || cursor.LastSyncedAt != stamp {
		t.Fatalf("compound cursor was not persisted compatibly: %+v", cursor)
	}
	files, err := filepath.Glob(filepath.Join(syncDir(ws), "conversations", "*.json"))
	if err != nil || len(files) != 3 {
		t.Fatalf("full page archives missing: %v %v", files, err)
	}
	if !strings.Contains(BuildSessionStartContext(ws), "分页当前订正") {
		t.Fatal("message cursor filtered complete metadata")
	}
}

func TestPullCompletedReplyWithOriginalMessageTimestampIsNew(t *testing.T) {
	ws := metadataWorkspace(t)
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		calls++
		messages := []SyncMessage{{ID: "request-u", Role: "user", Content: "原问题", CreateAt: at}}
		cursor, updated := "first-completed-page", at
		if calls > 1 {
			expected := "first-completed-page"
			if calls > 2 {
				expected = "reply-completed-page"
			}
			if req.Cursor != expected {
				http.Error(w, "persisted cursor missing", http.StatusBadRequest)
				return
			}
			// assistant 在此前 pending，完成后仍沿用最初 CreateAt。
			messages = append(messages, SyncMessage{ID: "request-a", Role: "assistant", Content: "稍后完成的新回复", CreateAt: at})
			cursor, updated = "reply-completed-page", at.Add(time.Minute)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{Cursor: cursor, LatestAt: updated.Format(time.RFC3339Nano), Conversations: []SyncConversation{{ID: "conversation", UpdateAt: updated, Messages: messages}}}})
	}))
	defer srv.Close()
	first, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || first.NewMessages != 1 {
		t.Fatalf("first complete message failed: %+v %v", first, err)
	}
	second, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || second.NewMessages != 1 {
		t.Fatalf("late completed reply was skipped or question duplicated: %+v %v", second, err)
	}
	third, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || third.NewMessages != 0 {
		t.Fatalf("completed reply was duplicated on retry: %+v %v", third, err)
	}
	files, _ := filepath.Glob(filepath.Join(syncDir(ws), "conversations", "*.json"))
	if len(files) != 1 {
		t.Fatal("completed conversation archive missing")
	}
	raw, err := os.ReadFile(files[0])
	var archive SyncConversation
	if err != nil || json.Unmarshal(raw, &archive) != nil || len(archive.Messages) != 2 {
		t.Fatalf("late completion missing from full archive: %s %v", raw, err)
	}
	foundReply := false
	for _, message := range archive.Messages {
		if message.ID == "request-a" && message.Content == "稍后完成的新回复" && message.CreateAt.Equal(at) {
			foundReply = true
		}
	}
	if !foundReply {
		t.Fatal("completed reply with original timestamp was not preserved")
	}
}

func TestPullLegacyServerFallsBackToTimestampWithSavedOpaqueCursor(t *testing.T) {
	ws := metadataWorkspace(t)
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	initial := CursorState{Version: 1, Cursor: "saved-from-new-server", LastSyncedAt: at.Format(time.RFC3339Nano)}
	raw, _ := json.Marshal(initial)
	if err := atomicWriteFile(filepath.Join(syncDir(ws), CursorFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.After != at.Add(time.Duration(calls)*time.Minute).Format(time.RFC3339Nano) || req.Cursor != initial.Cursor {
			http.Error(w, "legacy timestamp compatibility was lost", http.StatusBadRequest)
			return
		}
		calls++
		updated := at.Add(time.Duration(calls) * time.Minute)
		// 旧服务忽略未知 cursor，并且响应不返回 cursor 字段。
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"latest_at": updated.Format(time.RFC3339Nano), "has_more": calls < 2, "conversations": []SyncConversation{{ID: fmt.Sprintf("legacy-%d", calls), UpdateAt: updated, Messages: []SyncMessage{{ID: fmt.Sprintf("legacy-message-%d", calls), Role: "user", Content: "旧协议消息", CreateAt: updated}}}}}})
	}))
	defer srv.Close()
	result, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || calls != 2 || result.NewMessages != 2 || result.Cursor != "" {
		t.Fatalf("legacy fallback failed: %+v calls=%d %v", result, calls, err)
	}
	saved := loadCursor(filepath.Join(syncDir(ws), CursorFileName))
	if saved.Version != 1 || saved.Cursor != initial.Cursor || saved.LastSyncedAt != at.Add(2*time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("legacy fallback erased opaque backup or timestamp: %+v", saved)
	}
}

func TestPullFailedPageDoesNotPersistItsCompoundCursor(t *testing.T) {
	ws := metadataWorkspace(t)
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		calls++
		id, cursor, updated, more := "valid-conversation", "first-valid-page", at, true
		if calls > 1 {
			if req.Cursor != "first-valid-page" {
				http.Error(w, "successful page checkpoint missing", http.StatusBadRequest)
				return
			}
			id, cursor, updated, more = "", "failed-page", at.Add(time.Minute), false
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{Cursor: cursor, LatestAt: updated.Format(time.RFC3339Nano), HasMore: more, Conversations: []SyncConversation{{ID: id, UpdateAt: updated, Messages: []SyncMessage{{ID: fmt.Sprintf("message-%d", calls), Role: "user", Content: "问答", CreateAt: updated}}}}}})
	}))
	defer srv.Close()
	if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err == nil || !strings.Contains(err.Error(), "identity is missing") {
		t.Fatalf("bad page was not rejected: %v", err)
	}
	saved := loadCursor(filepath.Join(syncDir(ws), CursorFileName))
	if calls != 2 || saved.Cursor != "first-valid-page" || saved.LastSyncedAt != at.Format(time.RFC3339Nano) || len(saved.SeenMessageIDs) != 1 {
		t.Fatalf("failed page advanced checkpoint: calls=%d %+v", calls, saved)
	}
}

func TestPullOpaqueCursorStallCannotUseAdvancingTimestamp(t *testing.T) {
	ws := metadataWorkspace(t)
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{Cursor: "fixed-opaque-cursor", LatestAt: at.Add(time.Duration(calls-1) * time.Minute).Format(time.RFC3339Nano), HasMore: true}})
	}))
	defer srv.Close()
	if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err == nil || !strings.Contains(err.Error(), "did not advance") {
		t.Fatalf("opaque cursor stall was hidden by timestamp: %v", err)
	}
	saved := loadCursor(filepath.Join(syncDir(ws), CursorFileName))
	if calls != 2 || saved.Cursor != "fixed-opaque-cursor" || saved.LastSyncedAt != at.Format(time.RFC3339Nano) {
		t.Fatalf("stalled page advanced checkpoint: calls=%d %+v", calls, saved)
	}
}

func TestPullConsumesAllPagesAndKeepsFullArchive(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".private"), 0700); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		id, at, more := "first", base, true
		if req.After != "" {
			id, at, more = "second", base.Add(time.Minute), false
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{LatestAt: at.Format(time.RFC3339Nano), HasMore: more, Conversations: []SyncConversation{{ID: "study-session", UpdateAt: at, Messages: []SyncMessage{{ID: id, Role: "user", Content: strings.Repeat("完整记录", 3000), CreateAt: at}}}}}})
	}))
	defer s.Close()
	res, err := Pull(context.Background(), s.URL, "synthetic-token", ws, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || res.NewMessages != 2 || res.HasMore {
		t.Fatalf("incomplete sync: calls=%d result=%+v", calls, res)
	}
	files, err := filepath.Glob(filepath.Join(syncDir(ws), "conversations", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("archive missing: %v %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var archive SyncConversation
	if json.Unmarshal(raw, &archive) != nil || len(archive.Messages) != 2 {
		t.Fatal("bounded summary discarded complete records")
	}
}

func TestPullStopsWhenPaginationCursorDoesNotAdvance(t *testing.T) {
	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, ".private"), 0700)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{LatestAt: "2026-12-26T00:00:00Z", HasMore: true}})
	}))
	defer s.Close()
	if _, err := Pull(context.Background(), s.URL, "synthetic-token", ws, s.Client()); err == nil || !strings.Contains(err.Error(), "did not advance") {
		t.Fatalf("stalled cursor must be reported: %v", err)
	}
}
