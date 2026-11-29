package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func bridgeStoredAttachment(id string, data []byte) do.AIBridgeAttachment {
	hash := sha256.Sum256(data)
	return do.AIBridgeAttachment{ID: id, AdminID: 1, Name: "original.bin", MediaType: "application/octet-stream", Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:])}
}

func TestBridgeAttachmentStorageOriginalBytesAndNoReplacement(t *testing.T) {
	directory := t.TempDir()
	r := NewAIBridgeAttachmentFileRepo(directory)
	ctx := context.Background()
	data := []byte{0, 255, 7, 0, 42}
	file := bridgeStoredAttachment("attachment-00000001", data)
	if err := r.Put(ctx, 1, file, data); err != nil {
		t.Fatal(err)
	}
	if err := r.Put(ctx, 1, file, data); err != nil {
		t.Fatal("same file retry failed", err)
	}
	got, err := r.Read(ctx, 1, file)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("original bytes changed", err)
	}
	changed := bridgeStoredAttachment(file.ID, []byte{3, 4, 5, 6, 7})
	if err := r.Put(ctx, 1, changed, []byte{3, 4, 5, 6, 7}); err == nil {
		t.Fatal("existing identifier overwritten")
	}
	if _, err := r.Read(ctx, 2, file); !errors.Is(err, domainrepo.ErrAIBridgeAttachmentNotFound) {
		t.Fatal("another owner read file", err)
	}
	file.ID = "../outside-file"
	if err := r.Put(ctx, 1, file, data); err == nil {
		t.Fatal("path identifier accepted")
	}
	file = bridgeStoredAttachment("attachment-empty01", nil)
	if err := r.Put(ctx, 1, file, nil); err != nil {
		t.Fatal("empty file failed", err)
	}
	if got, err := r.Read(ctx, 1, file); err != nil || len(got) != 0 {
		t.Fatal("empty file changed", err)
	}
}

func TestBridgeAttachmentStorageCancellationCorruptionAndDeletion(t *testing.T) {
	directory := t.TempDir()
	r := NewAIBridgeAttachmentFileRepo(directory)
	data := []byte{1, 2}
	file := bridgeStoredAttachment("attachment-00000001", data)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Put(ctx, 1, file, data); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled write accepted", err)
	}
	ctx = context.Background()
	if err := r.Put(ctx, 1, file, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "admin-1", file.ID+".bin")
	if err := os.WriteFile(path, []byte{3, 4}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(ctx, 1, file); err == nil {
		t.Fatal("corrupt bytes accepted")
	}
	if err := os.Truncate(path, consts.AIBridgeAttachmentMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(ctx, 1, file); err == nil {
		t.Fatal("oversized file accepted")
	}
	if err := r.Delete(ctx, 1, file.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(ctx, 1, file.ID); err != nil {
		t.Fatal("missing delete not idempotent", err)
	}
	if _, err := r.Read(ctx, 1, file); !errors.Is(err, domainrepo.ErrAIBridgeAttachmentNotFound) {
		t.Fatal("deleted file still available")
	}
}

func TestBridgeAttachmentStoragePhysicalQuotaAndAtomicCollision(t *testing.T) {
	directory := t.TempDir()
	r := NewAIBridgeAttachmentFileRepo(directory)
	ctx := context.Background()
	owner := filepath.Join(directory, "admin-1")
	if err := os.Mkdir(owner, 0700); err != nil {
		t.Fatal(err)
	}
	orphanID := "unregistered-file01"
	orphan := filepath.Join(owner, orphanID+".bin")
	f, err := os.Create(orphan)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(consts.AIBridgeAttachmentQuotaBytes); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	data := []byte{1}
	file := bridgeStoredAttachment("attachment-00000001", data)
	if err := r.Put(ctx, 1, file, data); err == nil {
		t.Fatal("unregistered physical files bypassed quota")
	}
	if err := r.Delete(ctx, 1, orphanID); err != nil {
		t.Fatal(err)
	}
	other := NewAIBridgeAttachmentFileRepo(directory)
	var group sync.WaitGroup
	errorsOut := make(chan error, 2)
	for _, instance := range []*AIBridgeAttachmentFileRepo{r, other} {
		group.Add(1)
		go func(instance *AIBridgeAttachmentFileRepo) {
			defer group.Done()
			errorsOut <- instance.Put(ctx, 1, file, data)
		}(instance)
	}
	group.Wait()
	close(errorsOut)
	for err := range errorsOut {
		if err != nil {
			t.Fatal("same immutable concurrent upload failed", err)
		}
	}
	if got, err := r.Read(ctx, 1, file); err != nil || !bytes.Equal(got, data) {
		t.Fatal("atomic upload changed", err)
	}
	entries, err := os.ReadDir(owner)
	if err != nil || len(entries) != 1 {
		t.Fatal("temporary files leaked", err)
	}
}

func TestBridgeAttachmentStorageRejectsLinks(t *testing.T) {
	for _, location := range []string{"root", "owner", "file"} {
		t.Run(location, func(t *testing.T) {
			workspace := t.TempDir()
			directory := filepath.Join(workspace, "files")
			target := filepath.Join(workspace, "outside")
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
			link := directory
			if location != "root" {
				if err := os.Mkdir(directory, 0700); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(directory, "admin-1")
			}
			if location == "file" {
				if err := os.Mkdir(link, 0700); err != nil {
					t.Fatal(err)
				}
				target = filepath.Join(target, "outside.bin")
				if err := os.WriteFile(target, []byte{1}, 0600); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(link, "attachment-00000001.bin")
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skip("symbolic link unavailable:", err)
			}
			r := NewAIBridgeAttachmentFileRepo(directory)
			file := bridgeStoredAttachment("attachment-00000001", []byte{1})
			if err := r.Put(context.Background(), 1, file, []byte{1}); err == nil {
				t.Fatal("linked storage accepted")
			}
			if _, err := r.Read(context.Background(), 1, file); err == nil {
				t.Fatal("linked read accepted")
			}
			if err := r.Delete(context.Background(), 1, file.ID); err == nil {
				t.Fatal("linked deletion accepted")
			}
			if err := r.Prune(context.Background(), 1, do.AIBridgeAttachmentCleanup{Before: time.Now().Add(-time.Hour), MaxDeletes: 16}); err == nil {
				t.Fatal("linked cleanup accepted")
			}
			if _, err := os.Lstat(link); err != nil {
				t.Fatal("cleanup removed linked entry", err)
			}
		})
	}
}

func TestBridgeAttachmentStorageOrphanCleanupRecovers129Entries(t *testing.T) {
	directory := t.TempDir()
	owner := filepath.Join(directory, "admin-1")
	if err := os.Mkdir(owner, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	var keep []string
	for i := 0; i < 126; i++ {
		id := fmt.Sprintf("registered-file-%04d", i)
		keep = append(keep, id)
		path := filepath.Join(owner, id+".bin")
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	orphan := "unregistered-old01.bin"
	temporary := ".attachment-0123456789abcdef0123456789abcdef.tmp"
	for _, name := range []string{orphan, temporary} {
		path := filepath.Join(owner, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	fresh := filepath.Join(owner, "unregistered-new01.bin")
	if err := os.WriteFile(fresh, nil, 0600); err != nil {
		t.Fatal(err)
	}
	r := NewAIBridgeAttachmentFileRepo(directory)
	data := []byte{1}
	file := bridgeStoredAttachment("attachment-after01", data)
	if err := r.Put(context.Background(), 1, file, data); err == nil {
		t.Fatal("129-entry budget not enforced")
	}
	plan := do.AIBridgeAttachmentCleanup{RetainedIDs: keep, Before: time.Now().Add(-time.Hour), MaxDeletes: 16}
	if err := r.Prune(context.Background(), 1, plan); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{orphan, temporary} {
		if _, err := os.Stat(filepath.Join(owner, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("old managed orphan remained", err)
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("new unregistered file removed", err)
	}
	if _, err := os.Stat(filepath.Join(owner, keep[0]+".bin")); err != nil {
		t.Fatal("registered old file removed", err)
	}
	if err := r.Put(context.Background(), 1, file, data); err != nil {
		t.Fatal("129-entry crash residue did not recover", err)
	}
}

func TestBridgeAttachmentStorageCleanupBudgetUnknownAndCancelled(t *testing.T) {
	directory := t.TempDir()
	owner := filepath.Join(directory, "admin-1")
	if err := os.Mkdir(owner, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	for i := 0; i < 18; i++ {
		path := filepath.Join(owner, fmt.Sprintf("unregistered-%04d.bin", i))
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	unknown := filepath.Join(owner, "user-owned-note.txt")
	if err := os.WriteFile(unknown, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(unknown, old, old); err != nil {
		t.Fatal(err)
	}
	r := NewAIBridgeAttachmentFileRepo(directory)
	plan := do.AIBridgeAttachmentCleanup{Before: time.Now().Add(-time.Hour), MaxDeletes: 16}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Prune(ctx, 1, plan); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled cleanup acted", err)
	}
	entries, _ := os.ReadDir(owner)
	if len(entries) != 19 {
		t.Fatal("cancelled cleanup removed files")
	}
	if err := r.Prune(context.Background(), 1, plan); err != nil {
		t.Fatal(err)
	}
	entries, _ = os.ReadDir(owner)
	if len(entries) != 3 {
		t.Fatalf("cleanup did not respect shared sixteen-file budget: %d", len(entries))
	}
	if data, err := os.ReadFile(unknown); err != nil || string(data) != "preserve" {
		t.Fatal("unknown filename removed", err)
	}
}
