package repo

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStudyMemoryFileUncommittedEventDoesNotLoseRetry(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "训练完整归档")
	turn := studyTestTurn(1)
	raw, _ := json.Marshal(turn)
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	// 模拟已归档事件、尚未切换 current 时的中断。
	if err := os.WriteFile(filepath.Join(base, "events", turn.RequestID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	retry := turn
	retry.CompletedAt = time.Now()
	domain := domainservice.NewAIStudyMemoryDomainService()
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		return domain.AppendTurn(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, retry)
	}); err != nil {
		t.Fatalf("recover event: %v", err)
	}
	st := readStudyTest(t, r, 1, studyTestKey)
	if st.Revision != 2 || len(st.RecentTurns) != 1 || !st.RecentTurns[0].CompletedAt.Equal(turn.CompletedAt) {
		t.Fatalf("recovered event not committed faithfully: %#v", st)
	}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		return domain.AppendTurn(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, retry)
	}); err != nil || readStudyTest(t, r, 1, studyTestKey).Revision != 2 {
		t.Fatalf("recovered event not idempotent: %v", err)
	}
}

func TestStudyMemoryFileRejectsLinkedStorageAndMetadata(t *testing.T) {
	for _, position := range []string{"root", "current", "blobs"} {
		t.Run(position, func(t *testing.T) {
			base := t.TempDir()
			directory, outside := filepath.Join(base, "data"), filepath.Join(base, "outside")
			if err := os.Mkdir(outside, 0700); err != nil {
				t.Fatal(err)
			}
			r := NewAIStudyMemoryFileRepo(directory)
			if position != "root" {
				saveStudyTest(t, r, "save_request_00000001", 0, "完整归档")
			}
			link, target := directory, outside
			if position == "current" {
				link = filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "current.json")
				target = filepath.Join(outside, "current.json")
				raw, err := os.ReadFile(link)
				if err != nil || os.WriteFile(target, raw, 0600) != nil {
					t.Fatal("prepare owned test target")
				}
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			} else if position == "blobs" {
				link = filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "blobs")
				if err := os.Rename(link, filepath.Join(outside, "saved-blobs")); err != nil {
					t.Fatal(err)
				}
				target = filepath.Join(outside, "saved-blobs")
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			defer os.Remove(link)
			called := false
			err := r.Update(context.Background(), 1, studyTestKey, func(*do.AIStudyMemory) error { called = true; return nil })
			if err == nil || called {
				t.Fatal("linked private storage was read")
			}
		})
	}
}
