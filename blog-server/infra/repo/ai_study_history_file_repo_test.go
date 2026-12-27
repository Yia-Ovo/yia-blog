package repo

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStudyHistoryReadsEvictedAndLateCommittedTurnsWithoutChangingPhoneState(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "完整原档_SHA_END")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	for i := 0; i < 10; i++ {
		if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurn(st, access, studyTestTurn(i)) }); err != nil {
			t.Fatal(err)
		}
	}
	before := readStudyTest(t, r, 1, studyTestKey)
	late := studyTestTurn(99)
	late.Question = "第42题\nA.完整选项\nB.最后选项"
	late.Answer = strings.Repeat("解释", 3000) + "LATE_ANSWER_END"
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, late, 1) }); err != nil {
		t.Fatal(err)
	}
	selection, err := domain.HistorySelection(&before, access, do.AIStudyHistoryQuery{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	source, err := r.WalkStudyHistory(context.Background(), 1, studyTestKey, func(v do.AIStudyHistoryRecord) error {
		if v.Turn != nil {
			return selection.AddTurn(*v.Turn, v.Source)
		}
		return selection.ReadArchive(v.Archive, v.Source)
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := selection.Finish(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Turns) != 11 || len(page.ArchiveBlocks) != 1 || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("history was evicted or late answer overwrote phone state")
	}
	var found bool
	for _, turn := range page.Turns {
		if turn.RequestID == late.RequestID {
			found = turn.Question == late.Question && turn.Answer == late.Answer
		}
	}
	if !found {
		t.Fatal("late raw original lost or clipped")
	}
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	marker := filepath.Join(base, "committed", late.RequestID+".txt")
	if err := os.WriteFile(marker, []byte(strings.Repeat("0", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.WalkStudyHistory(context.Background(), 1, studyTestKey, func(do.AIStudyHistoryRecord) error { return nil }); err == nil {
		t.Fatal("corrupted event accepted as original")
	}
}

func TestStudyHistoryRejectsCanceledForeignAndChangedArchive(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "完整原档")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.WalkStudyHistory(ctx, 1, studyTestKey, func(do.AIStudyHistoryRecord) error { return nil }); err == nil {
		t.Fatal("canceled read continued")
	}
	if _, err := r.WalkStudyHistory(context.Background(), 2, studyTestKey, func(do.AIStudyHistoryRecord) error { return nil }); err == nil {
		t.Fatal("foreign owner saw history")
	}
	if _, err := os.Stat(filepath.Join(directory, "admin-2")); !os.IsNotExist(err) {
		t.Fatal("history read created foreign-owner directory")
	}
	st := readStudyTest(t, r, 1, studyTestKey)
	blob := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "blobs", st.ArchiveSHA256+".txt")
	if err := os.WriteFile(blob, []byte("篡改原档"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.WalkStudyHistory(context.Background(), 1, studyTestKey, func(do.AIStudyHistoryRecord) error { return nil }); err == nil {
		t.Fatal("changed archive accepted")
	}
	digest := sha256.Sum256([]byte("完整原档"))
	if st.ArchiveSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatal("fixture archive hash differed")
	}
}
