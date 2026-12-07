package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestImportCatalogBeforeBodyAndIndependentWatermarks(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now().UTC()
	id := "catalog-thread-0001"
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: id, Archived: true}}, now); err != nil {
		t.Fatal(err)
	}
	active := false
	value := do.AIImportedThread{AdminID: 1, ID: id, Title: "较新正文", Workspace: "yia-blog", UpdatedAt: now.Add(time.Minute), Archived: &active, CatalogUpdatedAt: now.Add(-time.Minute), Messages: []do.AIMessage{{ID: "original", Role: "user", Content: "保留正文"}}}
	if err := r.Put(ctx, value); err != nil {
		t.Fatal(err)
	}
	check := func(wantArchived bool, wantTitle string) {
		t.Helper()
		stored, err := NewAIImportFileRepo(directory).Get(ctx, 1, id)
		if err != nil || stored.Archived == nil || *stored.Archived != wantArchived || stored.Title != wantTitle || len(stored.Messages) != 1 || stored.Messages[0].Content != "保留正文" {
			t.Fatalf("catalog or body lost: %+v %v", stored, err)
		}
	}
	check(true, "较新正文")
	// 无目录字段的旧同步器即使正文较新，也不能清除先到的归档目录。
	value.Archived, value.CatalogUpdatedAt, value.Title = nil, time.Time{}, "最新正文"
	value.UpdatedAt = now.Add(2 * time.Minute)
	if err := r.Put(ctx, value); err != nil {
		t.Fatal(err)
	}
	check(true, "最新正文")
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: id, Archived: false}}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: id, Archived: true}}, now); err != nil {
		t.Fatal(err)
	}
	check(false, "最新正文")
	older := value
	older.Title, older.UpdatedAt = "迟到正文", now.Add(-time.Hour)
	archived := true
	older.Archived, older.CatalogUpdatedAt = &archived, now.Add(2*time.Second)
	if err := r.Put(ctx, older); err != nil {
		t.Fatal(err)
	}
	check(true, "最新正文")
}

func TestImportCatalogKeepsLegacyBodyDirectoryAndRejectsCorruption(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now()
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: "catalog-only-00001", Archived: true}}, now); err != nil {
		t.Fatal(err)
	}
	if list, err := r.List(ctx, 1); err != nil || len(list) != 0 {
		t.Fatalf("catalog leaked into history: %+v %v", list, err)
	}
	for index := 0; index < consts.AIImportMaxThreads; index++ {
		value := do.AIImportedThread{AdminID: 1, ID: fmt.Sprintf("quota-thread-%06d", index), Title: "历史", Workspace: "yia-blog", UpdatedAt: now, Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "保留"}}}
		if err := r.Put(ctx, value); err != nil {
			t.Fatalf("catalog consumed body quota at %d: %v", index, err)
		}
	}
	if list, err := r.List(ctx, 1); err != nil || len(list) != consts.AIImportMaxThreads {
		t.Fatalf("body quota mismatch: %d %v", len(list), err)
	}
	// 旧版本会把正文目录中的每个 JSON 当成会话，并按所有目录项计算配额。
	entries, err := os.ReadDir(filepath.Join(directory, "admin-1"))
	if err != nil || len(entries) != consts.AIImportMaxThreads {
		t.Fatalf("legacy body quota changed: %d %v", len(entries), err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" || !aiImportID.MatchString(entry.Name()[:len(entry.Name())-5]) {
			t.Fatalf("legacy reader would receive a non-conversation entry: %s", entry.Name())
		}
	}
	path := filepath.Join(directory, ".catalogs", "admin-1.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"admin_id":2,"entries":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(ctx, 1); err == nil {
		t.Fatal("foreign owner catalog accepted")
	}
	missingArchive := fmt.Sprintf(`{"version":1,"admin_id":1,"entries":{"quota-thread-000000":{"observed_at":%q}}}`, now.Format(time.RFC3339Nano))
	if err := os.WriteFile(path, []byte(missingArchive), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(ctx, 1); err == nil {
		t.Fatal("missing archive state defaulted to active")
	}
	if err := r.Put(ctx, do.AIImportedThread{AdminID: 1, ID: "quota-thread-000000", Title: "new", Workspace: "yia-blog", UpdatedAt: now}); err == nil {
		t.Fatal("corrupt catalog bypassed by body rewrite")
	}
}

func TestImportCatalogConcurrentBodyWritesKeepLatestDirectory(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now()
	id := "concurrent-thread-001"
	var wait sync.WaitGroup
	for index := 0; index < 20; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			active := false
			value := do.AIImportedThread{AdminID: 1, ID: id, Title: "原历史", Workspace: "yia-blog", UpdatedAt: now.Add(time.Duration(index) * time.Second), Archived: &active, CatalogUpdatedAt: now.Add(-time.Hour), Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "保留正文"}}}
			if err := r.Put(ctx, value); err != nil {
				t.Error(err)
			}
		}(index)
	}
	wait.Add(1)
	go func() {
		defer wait.Done()
		if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: id, Archived: true}}, now.Add(time.Minute)); err != nil {
			t.Error(err)
		}
	}()
	wait.Wait()
	stored, err := NewAIImportFileRepo(directory).Get(ctx, 1, id)
	if err != nil || stored.Archived == nil || !*stored.Archived || !stored.UpdatedAt.Equal(now.Add(19*time.Second)) || len(stored.Messages) != 1 {
		t.Fatalf("concurrent write lost catalog or latest body: %+v %v", stored, err)
	}
}
