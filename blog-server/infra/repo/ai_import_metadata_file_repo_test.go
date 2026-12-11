package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func metadataImportSample(adminID uint64, id string, now time.Time) do.AIImportedThread {
	active := false
	return do.AIImportedThread{AdminID: adminID, ID: id, Title: "旧标题", Workspace: "yia-blog", UpdatedAt: now, Archived: &active, CatalogUpdatedAt: now, Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: strings.Repeat("synthetic history ", 4000)}}}
}

func countImportMetadataReads(r *AIImportFileRepo) map[string]int {
	reads := map[string]int{}
	read := r.readMetadata
	r.readMetadata = func(path string) ([]byte, error) {
		reads[path]++
		return read(path)
	}
	return reads
}

func TestAIImportMetadataWarmListAvoidsBodyReadsAndUsesCurrentCatalog(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now().UTC()
	first := metadataImportSample(1, "metadata-thread-001", now)
	second := metadataImportSample(1, "metadata-thread-002", now)
	for _, value := range []do.AIImportedThread{first, second} {
		if err := r.Put(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	reads := countImportMetadataReads(r)
	firstPath := filepath.Join(directory, "admin-1", first.ID+".json")
	secondPath := filepath.Join(directory, "admin-1", second.ID+".json")
	list, err := r.List(ctx, 1)
	if err != nil || len(list) != 2 || reads[firstPath] != 1 || reads[secondPath] != 1 {
		t.Fatalf("cold metadata read: entries=%d reads=%v err=%v", len(list), reads, err)
	}
	for _, value := range list {
		if value.Messages != nil || value.Archived == nil || *value.Archived {
			t.Fatal("metadata included body or incorrect directory state")
		}
		*value.Archived = true
	}
	list, err = r.List(ctx, 1)
	if err != nil || len(list) != 2 || reads[firstPath] != 1 || reads[secondPath] != 1 || *list[0].Archived || *list[1].Archived {
		t.Fatalf("warm list reread body or retained caller mutation: %v %v", reads, err)
	}
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: first.ID, Archived: true}}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, err = r.List(ctx, 1)
	if err != nil || reads[firstPath] != 1 || reads[secondPath] != 1 {
		t.Fatalf("catalog-only update reread bodies: %v %v", reads, err)
	}
	for _, value := range list {
		if (value.ID == first.ID) != *value.Archived {
			t.Fatal("warm metadata bypassed current archive catalog")
		}
	}
	first.Title, first.UpdatedAt = "更新标题", now.Add(2*time.Minute)
	if err := r.Put(ctx, first); err != nil {
		t.Fatal(err)
	}
	list, err = r.List(ctx, 1)
	if err != nil || list[0].Title != first.Title || !*list[0].Archived || reads[firstPath] != 2 || reads[secondPath] != 1 {
		t.Fatalf("single body update invalidation: %+v %v %v", list, reads, err)
	}
	catalogPath := r.catalogPath(1)
	catalog, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(`{"version":1,"admin_id":2,"entries":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(ctx, 1); err == nil {
		t.Fatal("warm metadata accepted foreign-owner catalog")
	}
	if err := os.WriteFile(catalogPath, []byte(`{"version":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(ctx, 1); err == nil {
		t.Fatal("warm metadata fell back around corrupt catalog")
	}
	if err := os.WriteFile(catalogPath, catalog, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: first.ID, Archived: false}}, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, err = r.List(ctx, 1)
	if err != nil || *list[0].Archived || reads[firstPath] != 2 || reads[secondPath] != 1 {
		t.Fatal("new unarchive catalog did not apply without body reread")
	}
}

func TestAIImportMetadataAtomicReplacementDeletionAndAccounts(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now().UTC()
	first := metadataImportSample(1, "metadata-replace-001", now)
	other := metadataImportSample(2, first.ID, now)
	other.Title = "另一账号"
	for _, value := range []do.AIImportedThread{first, other} {
		if err := r.Put(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	reads := countImportMetadataReads(r)
	path := filepath.Join(directory, "admin-1", first.ID+".json")
	for _, adminID := range []uint64{1, 2, 1} {
		list, err := r.List(ctx, adminID)
		if err != nil || len(list) != 1 || list[0].AdminID != adminID || (adminID == 2) != (list[0].Title == other.Title) {
			t.Fatalf("metadata crossed accounts: %+v %v", list, err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(path), ".replacement")
	if err := os.WriteFile(replacement, []byte(strings.Replace(string(data), first.Title, "新标题", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	list, err := r.List(ctx, 1)
	if err != nil || len(list) != 1 || list[0].Title != "新标题" || reads[path] != 2 {
		t.Fatalf("same-size/time atomic replacement stayed stale: %+v %v %v", list, reads, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if list, err := r.List(ctx, 1); err != nil || len(list) != 0 {
		t.Fatal("deleted import remained in metadata list")
	}
	if _, exists := r.metadata[path]; exists {
		t.Fatal("deleted metadata was not evicted")
	}
	if err := os.Remove(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(path), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(ctx, 1); err == nil {
		t.Fatal("invalid account directory accepted")
	}
}

func TestAIImportMetadataCorruptBodyIsIsolatedAndDetailStillFails(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	r := NewAIImportFileRepo(directory)
	now := time.Now().UTC()
	good := metadataImportSample(1, "metadata-valid-0001", now)
	bad := metadataImportSample(1, "metadata-broken-001", now)
	for _, value := range []do.AIImportedThread{good, bad} {
		if err := r.Put(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(directory, "admin-1", bad.ID+".json")
	if err := os.WriteFile(path, []byte(`{"version":`), 0600); err != nil {
		t.Fatal(err)
	}
	reads := countImportMetadataReads(r)
	for range 2 {
		list, err := r.List(ctx, 1)
		if err != nil || len(list) != 1 || list[0].ID != good.ID {
			t.Fatalf("broken import blocked valid metadata: %+v %v", list, err)
		}
	}
	if reads[path] != 1 {
		t.Fatal("unchanged broken body repeatedly decoded")
	}
	if _, err := r.Get(ctx, 1, bad.ID); err == nil {
		t.Fatal("broken detail accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.List(canceled, 1); err != context.Canceled {
		t.Fatalf("canceled list accepted cache: %v", err)
	}
}

func TestAIImportMetadataCacheBoundedAcrossAdmins(t *testing.T) {
	ctx := context.Background()
	r := NewAIImportFileRepo(t.TempDir())
	now := time.Now().UTC()
	for index := 1; index <= consts.AIImportMaxThreads+1; index++ {
		value := metadataImportSample(uint64(index), fmt.Sprintf("metadata-bound-%04d", index), now)
		value.Messages = []do.AIMessage{{ID: "u1", Role: "user", Content: "synthetic"}}
		if err := r.Put(ctx, value); err != nil {
			t.Fatal(err)
		}
		if list, err := r.List(ctx, value.AdminID); err != nil || len(list) != 1 {
			t.Fatalf("bounded cache lost current administrator: %v", err)
		}
		if len(r.metadata) > consts.AIImportMaxThreads {
			t.Fatal("metadata cache grew beyond import capacity")
		}
	}
}

func TestAIImportMetadataTransientReadFailureRecoversWithoutFileChange(t *testing.T) {
	ctx := context.Background()
	r := NewAIImportFileRepo(t.TempDir())
	value := metadataImportSample(1, "metadata-retry-0001", time.Now().UTC())
	if err := r.Put(ctx, value); err != nil {
		t.Fatal(err)
	}
	read := r.readMetadata
	attempts := 0
	r.readMetadata = func(path string) ([]byte, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("synthetic transient IO failure")
		}
		return read(path)
	}
	if list, err := r.List(ctx, 1); err != nil || len(list) != 0 {
		t.Fatalf("transient read did not isolate its entry: %+v %v", list, err)
	}
	if list, err := r.List(ctx, 1); err != nil || len(list) != 1 || list[0].ID != value.ID || attempts != 2 {
		t.Fatalf("unchanged file did not recover on retry: %+v attempts=%d err=%v", list, attempts, err)
	}
	if _, err := r.List(ctx, 1); err != nil || attempts != 2 {
		t.Fatal("recovered metadata did not use cache")
	}
}
