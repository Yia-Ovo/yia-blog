package cloudsync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func metadataWorkspace(t *testing.T) string {
	t.Helper()
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".private"), 0o700); err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestPullCurrentMetadataCorrectionDeletionAndMemoryClear(t *testing.T) {
	ws := metadataWorkspace(t)
	base := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	score := 90
	payload := SyncResp{MetadataComplete: true, ProjectMemory: "旧记忆标记", LearningRecords: []SyncLearningRecord{{ID: "learning_record_0001", Question: "原问题", Answer: "旧答案标记", Correction: "旧订正标记", NextStep: "下一题", Score: &score, UpdatedAt: base}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": payload})
	}))
	defer srv.Close()
	pull := func() {
		t.Helper()
		if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err != nil {
			t.Fatal(err)
		}
	}
	pull()
	current := BuildSessionStartContext(ws)
	if !strings.Contains(current, "旧订正标记") || !strings.Contains(current, "旧记忆标记") || !strings.Contains(current, "评分：90") {
		t.Fatalf("current metadata was not injected: %q", current)
	}
	// 历史问答保留在原摘要中，但不能恢复已经修改的用户结论。
	if err := os.WriteFile(filepath.Join(syncDir(ws), HandoffFileName), []byte("旧订正标记、旧记忆标记、旧答案标记"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload.LearningRecords[0].Correction = "最新订正标记"
	payload.LearningRecords[0].Answer = "最新答案标记"
	payload.LearningRecords[0].UpdatedAt = base.Add(time.Minute)
	payload.ProjectMemory = "最新记忆标记"
	pull()
	current = BuildSessionStartContext(ws)
	if !strings.Contains(current, "最新订正标记") || !strings.Contains(current, "最新记忆标记") || strings.Contains(current, "旧订正标记") || strings.Contains(current, "旧记忆标记") || strings.Contains(current, "旧答案标记") {
		t.Fatalf("correction did not replace old metadata: %q", current)
	}
	payload.LearningRecords = []SyncLearningRecord{}
	payload.ProjectMemory = ""
	pull()
	current = BuildSessionStartContext(ws)
	if !strings.Contains(current, "当前学习记录：空") || !strings.Contains(current, "当前项目记忆：空") || strings.Contains(current, "最新订正标记") || strings.Contains(current, "旧订正标记") {
		t.Fatalf("deleted metadata was resurrected: %q", current)
	}
	var persisted learningSnapshot
	raw, err := os.ReadFile(filepath.Join(syncDir(ws), LearningCurrentFileName))
	if err != nil || json.Unmarshal(raw, &persisted) != nil || persisted.LearningRecords == nil || len(persisted.LearningRecords) != 0 {
		t.Fatalf("empty authoritative snapshot not persisted: %s %v", raw, err)
	}
}

func TestPullOldServerPreservesCurrentMetadata(t *testing.T) {
	ws := metadataWorkspace(t)
	records := []SyncLearningRecord{{ID: "learning_record_0001", Question: "当前问题", Correction: "保留当前订正", UpdatedAt: time.Now().UTC()}}
	if err := saveCurrentMetadata(syncDir(ws), records, "保留当前记忆"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 模拟没有 metadata_complete 字段的旧服务。
		_, _ = io.WriteString(w, `{"code":200,"data":{"conversations":[],"has_more":false}}`)
	}))
	defer srv.Close()
	if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err != nil {
		t.Fatal(err)
	}
	current := BuildSessionStartContext(ws)
	if !strings.Contains(current, "保留当前订正") || !strings.Contains(current, "保留当前记忆") {
		t.Fatalf("old service erased supported snapshots: %q", current)
	}
}

func TestPullCurrentMetadataAcrossPagesPreservesConversationArchive(t *testing.T) {
	ws := metadataWorkspace(t)
	base := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req SyncReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		id, at, more, correction := "page1", base, true, "第一页訂正"
		if req.After != "" {
			id, at, more, correction = "page2", base.Add(time.Minute), false, "第二页最新订正"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": SyncResp{MetadataComplete: true, ProjectMemory: "分页当前记忆", LearningRecords: []SyncLearningRecord{{ID: "learning_record_0001", Question: "问题", Correction: correction, UpdatedAt: at}}, LatestAt: at.Format(time.RFC3339Nano), HasMore: more, Conversations: []SyncConversation{{ID: "conversation", UpdateAt: at, Messages: []SyncMessage{{ID: id, Role: "user", Content: id, CreateAt: at}}}}}})
	}))
	defer srv.Close()
	result, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client())
	if err != nil || calls != 2 || result.NewMessages != 2 || result.HasMore {
		t.Fatalf("paged metadata pull failed: %+v calls=%d %v", result, calls, err)
	}
	current := BuildSessionStartContext(ws)
	if !strings.Contains(current, "第二页最新订正") || strings.Contains(current, "第一页訂正") {
		t.Fatalf("last complete snapshot not current: %q", current)
	}
	files, err := filepath.Glob(filepath.Join(syncDir(ws), "conversations", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("archive missing: %v %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	var archive SyncConversation
	if err != nil || json.Unmarshal(raw, &archive) != nil || len(archive.Messages) != 2 {
		t.Fatalf("metadata replaced question archive: %s %v", raw, err)
	}
}

func TestBuildCurrentMetadataRejectsMixedSnapshotsWithoutOldHandoff(t *testing.T) {
	ws := metadataWorkspace(t)
	records := []SyncLearningRecord{{ID: "learning_record_0001", Question: "问题", Correction: "旧状态标记", UpdatedAt: time.Now().UTC()}}
	if err := saveCurrentMetadata(syncDir(ws), records, "旧记忆标记"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(syncDir(ws), MemoryCurrentFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot memorySnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.SnapshotID = "different-generation"
	raw, _ = json.Marshal(snapshot)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(syncDir(ws), HandoffFileName), []byte("旧状态标记"), 0o600); err != nil {
		t.Fatal(err)
	}
	current := BuildSessionStartContext(ws)
	if !strings.Contains(current, "暂不可核验") || strings.Contains(current, "旧状态标记") || strings.Contains(current, "旧记忆标记") {
		t.Fatalf("mixed snapshot fell back to stale history: %q", current)
	}
}

func TestPullLargeEscapedCurrentMetadataAndBoundedUnicodeContext(t *testing.T) {
	ws := metadataWorkspace(t)
	records := make([]SyncLearningRecord, 100)
	for i := range records {
		records[i] = SyncLearningRecord{ID: fmt.Sprintf("learning_record_%04d", i), Question: "问题", Answer: strings.Repeat("\x01", 12000), Correction: strings.Repeat("汉😀", 300), NextStep: strings.Repeat("继续😀", 200), UpdatedAt: time.Now().UTC()}
	}
	data := SyncResp{MetadataComplete: true, LearningRecords: records, ProjectMemory: strings.Repeat("项目记忆😀", 300)}
	raw, err := json.Marshal(map[string]any{"code": 200, "data": data})
	if err != nil || len(raw) <= 2<<20 || len(raw) > maxResponseBytes {
		t.Fatalf("escaped large response fixture invalid: %d %v", len(raw), err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err != nil {
		t.Fatal(err)
	}
	current := BuildSessionStartContext(ws)
	if !utf8.ValidString(current) || utf8.RuneCountInString(current) > maxInjectRunes || !strings.Contains(current, "当前学习记录与项目记忆") {
		t.Fatalf("unbounded or invalid Unicode context: runes=%d", utf8.RuneCountInString(current))
	}
	var persisted learningSnapshot
	file, err := os.ReadFile(filepath.Join(syncDir(ws), LearningCurrentFileName))
	if err != nil || json.Unmarshal(file, &persisted) != nil || len(persisted.LearningRecords) != 100 || len(persisted.LearningRecords[0].Answer) != 12000 {
		t.Fatal("bounded context discarded full current records")
	}
}

func TestPullRejectsOversizedResponseBeforeChangingSnapshotOrCursor(t *testing.T) {
	ws := metadataWorkspace(t)
	if err := saveCurrentMetadata(syncDir(ws), []SyncLearningRecord{{ID: "learning_record_0001", Question: "问题", Correction: "既有当前订正"}}, "既有记忆"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat(" ", maxResponseBytes+1))
	}))
	defer srv.Close()
	if _, err := Pull(context.Background(), srv.URL, "synthetic-token", ws, srv.Client()); err == nil || !strings.Contains(err.Error(), "response exceeds limit") {
		t.Fatalf("oversized response not reported: %v", err)
	}
	if _, err := os.Stat(filepath.Join(syncDir(ws), CursorFileName)); !os.IsNotExist(err) {
		t.Fatalf("oversized response advanced cursor: %v", err)
	}
	if !strings.Contains(BuildSessionStartContext(ws), "既有当前订正") {
		t.Fatal("oversized response changed current snapshot")
	}
}
