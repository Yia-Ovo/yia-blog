package repo

import (
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestForkStorageImmutablePrivateAndIntegrityChecked(t *testing.T) {
	root := t.TempDir()
	r := NewAIForkFileRepo(root)
	flag := false
	ctx := context.Background()
	source := do.AIImportedThread{AdminID: 1, ID: "source-00000000001", Title: "原始", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: &flag, CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "原始消息", Status: "completed"}}}
	digest, _ := do.AIForkDigest(source)
	value := &do.AIForkSnapshot{AdminID: 1, ID: "snapshot-00000001", ModelKey: "default", Digest: digest, CreatedAt: time.Now(), Source: source, Messages: source.Messages}
	if err := r.Put(ctx, value); err != nil {
		t.Fatal(err)
	}
	if err := r.Put(ctx, value); err == nil {
		t.Fatal("existing snapshot replaced")
	}
	got, err := r.Get(ctx, 1, value.ID)
	if err != nil || got.Source.Messages[0].Content != "原始消息" || got.Digest != digest {
		t.Fatalf("round trip: %v %v", got, err)
	}
	if _, err := r.Get(ctx, 2, value.ID); err == nil {
		t.Fatal("foreign snapshot read")
	}
	if _, err := r.Get(ctx, 1, "../../outside"); err == nil {
		t.Fatal("unsafe ID read")
	}
	file := filepath.Join(root, "admin-1", value.ID+".json")
	bytes, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err = json.Unmarshal(bytes, &stored); err != nil {
		t.Fatal(err)
	}
	stored["source"].(map[string]any)["title"] = "篡改"
	bytes, _ = json.Marshal(stored)
	if err = os.WriteFile(file, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, 1, value.ID); err == nil {
		t.Fatal("corrupted source accepted")
	}
}
