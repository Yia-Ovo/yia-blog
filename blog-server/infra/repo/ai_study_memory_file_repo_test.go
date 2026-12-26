package repo

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const studyTestLink = "study_link_00000001"
const studyTestKey = "yia-blog:gx-police-ai-exam"

var studyReadOnly = errors.New("study read-only")

func readStudyTest(t *testing.T, r *AIStudyMemoryFileRepo, adminID uint64, linkID string) do.AIStudyMemory {
	t.Helper()
	var result do.AIStudyMemory
	err := r.Update(context.Background(), adminID, linkID, func(st *do.AIStudyMemory) error {
		result = *st
		return studyReadOnly
	})
	if !errors.Is(err, studyReadOnly) {
		t.Fatalf("read: %v", err)
	}
	return result
}

func saveStudyTest(t *testing.T, r *AIStudyMemoryFileRepo, request string, revision uint64, archive string) {
	t.Helper()
	domain := domainservice.NewAIStudyMemoryDomainService()
	err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.OriginLinkID = studyTestLink
		_, err := domain.Save(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, request, revision, "训练摘要", "订正进度", "当前待答题", archive, time.Now())
		return err
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
}

func studyTestTurn(i int) do.AIStudyTurn {
	return do.AIStudyTurn{RequestID: fmt.Sprintf("turn_request_%08d", i), ConversationID: "study_chat_00000001", Question: fmt.Sprintf("完整问题%d", i), Answer: fmt.Sprintf("完整订正和下一题%d", i), CompletedAt: time.Date(2026, 12, 17, 1, i, 0, 0, time.UTC)}
}

func TestStudyMemoryFilePreservesArchivesAndIsolatesOrigins(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	archive1 := "# 原训练档案\n" + strings.Repeat("完整训练记录\n", 2000)
	saveStudyTest(t, r, "save_request_00000001", 0, archive1)
	first := readStudyTest(t, r, 1, studyTestKey)
	if first.Revision != 1 || first.Archive != "" || first.LastSaveRequestID != "save_request_00000001" {
		t.Fatalf("current round-trip: %#v", first)
	}
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	raw, err := os.ReadFile(filepath.Join(base, "blobs", first.ArchiveSHA256+".txt"))
	if err != nil || string(raw) != archive1 {
		t.Fatalf("full archive was lost: %v", err)
	}
	saveStudyTest(t, r, "save_request_00000002", 1, "第二份完整归档")
	if _, err := os.Stat(filepath.Join(base, "blobs", first.ArchiveSHA256+".txt")); err != nil {
		t.Fatal("old archive removed")
	}
	current, err := os.ReadFile(filepath.Join(base, "current.json"))
	if err != nil || strings.Contains(string(current), archive1) || len(current) > 4096 {
		t.Fatalf("archive leaked into bounded metadata: %v", err)
	}
	for _, origin := range []struct {
		admin uint64
		link  string
	}{{2, studyTestKey}, {1, "yia-blog:other-topic"}} {
		if state := readStudyTest(t, r, origin.admin, origin.link); state.Revision != 0 {
			t.Fatal("another account or link inherited private memory")
		}
	}
	before := readStudyTest(t, r, 1, studyTestKey)
	err = r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.AdminID = 2
		return nil
	})
	if err == nil || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("foreign ownership mutation was written")
	}
}

func TestStudyMemoryFileArchivesAllTurnsAndRejectsOldReplayChanges(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "首份训练归档")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	var workers sync.WaitGroup
	errorsCh := make(chan error, 20)
	for i := 0; i < 20; i++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			errorsCh <- r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
				return domain.AppendTurn(st, access, studyTestTurn(index))
			})
		}(i)
	}
	workers.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	before := readStudyTest(t, r, 1, studyTestKey)
	if before.Revision != 21 || len(before.RecentTurns) != 7 {
		t.Fatalf("concurrent state: %#v", before)
	}
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	files, err := os.ReadDir(filepath.Join(base, "events"))
	if err != nil || len(files) != 20 {
		t.Fatalf("missing old full events: %d %v", len(files), err)
	}
	seen := map[string]bool{}
	for _, turn := range before.RecentTurns {
		seen[turn.RequestID] = true
	}
	var old do.AIStudyTurn
	for i := 0; i < 20; i++ {
		candidate := studyTestTurn(i)
		if !seen[candidate.RequestID] {
			old = candidate
			break
		}
	}
	old.CompletedAt = time.Now()
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurn(st, access, old) }); err != nil {
		t.Fatalf("same archived turn retry: %v", err)
	}
	if after := readStudyTest(t, r, 1, studyTestKey); !reflect.DeepEqual(before, after) {
		t.Fatal("old replay moved into current history or advanced revision")
	}
	old.Answer = "替换旧答案"
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurn(st, access, old) }); err == nil {
		t.Fatal("old event overwritten")
	}
	if after := readStudyTest(t, r, 1, studyTestKey); !reflect.DeepEqual(before, after) {
		t.Fatal("conflicting replay modified current")
	}
}

func TestStudyMemoryFileCallbackFailureCancellationAndOversize(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "训练归档")
	before := readStudyTest(t, r, 1, studyTestKey)
	err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.Summary = "不应保存"
		return studyReadOnly
	})
	if !errors.Is(err, studyReadOnly) || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("failed callback changed metadata")
	}
	ctx, cancel := context.WithCancel(context.Background())
	err = r.Update(ctx, 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.Summary = "取消后不应保存"
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("canceled callback changed metadata")
	}
	for _, id := range []string{"../study_link_000001", "study/link_00000001", `study\link_00000001`} {
		if err := r.Update(context.Background(), 1, id, func(*do.AIStudyMemory) error { return nil }); err == nil {
			t.Fatal("path traversal accepted")
		}
	}
	current := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "current.json")
	if err := os.WriteFile(current, []byte(strings.Repeat("a", studyCurrentMaxBytes+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(context.Background(), 1, studyTestKey, func(*do.AIStudyMemory) error { return studyReadOnly }); err == nil || errors.Is(err, studyReadOnly) {
		t.Fatal("oversized metadata was loaded")
	}
}

func TestStudyMemoryFileRetainsSaveIdempotencyAcrossTurns(t *testing.T) {
	r := NewAIStudyMemoryFileRepo(t.TempDir())
	saveStudyTest(t, r, "save_request_00000001", 0, "首份训练归档")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurn(st, access, studyTestTurn(1)) }); err != nil {
		t.Fatal(err)
	}
	saveStudyTest(t, r, "save_request_00000001", 0, "首份训练归档")
	if state := readStudyTest(t, r, 1, studyTestKey); state.Revision != 2 {
		t.Fatal("same save retry advanced revision")
	}
	saveStudyTest(t, r, "save_request_00000002", 2, "第二份训练归档")
	before := readStudyTest(t, r, 1, studyTestKey)
	err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		_, err := domain.Save(st, access, "save_request_00000001", 3, "训练摘要", "订正进度", "当前待答题", "首份训练归档", time.Now())
		return err
	})
	if err == nil || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("older save request reused after a later save")
	}
}
