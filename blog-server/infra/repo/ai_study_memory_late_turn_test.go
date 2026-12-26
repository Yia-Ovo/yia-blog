package repo

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStudyMemoryFileLatePCReplyPreservesPhoneStateAndFullDurableEvent(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "完整初始训练归档")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	phone := studyTestTurn(1)
	phone.Answer = "手机最新进度与下一题"
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, phone, 1) }); err != nil {
		t.Fatal(err)
	}
	before := readStudyTest(t, r, 1, studyTestKey)
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	current := filepath.Join(base, "current.json")
	beforeJSON, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(current)
	if err != nil {
		t.Fatal(err)
	}
	pc := do.AIStudyTurn{RequestID: "pc_late_turn_000001", ConversationID: "native.session-0001", Question: strings.Repeat("原本机完整问题", 300), Answer: strings.Repeat("字", 12000), CompletedAt: time.Now().Add(24 * time.Hour)}
	archivedOnly := false
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.OriginLinkID = "another_link_000001"
		err := domain.AppendTurnAtRevision(st, access, pc, 1)
		archivedOnly = st.ArchivedOnly
		return err
	}); err != nil || !archivedOnly {
		t.Fatalf("late event not archived: %v", err)
	}
	afterJSON, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(current)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeJSON, afterJSON) || !beforeInfo.ModTime().Equal(afterInfo.ModTime()) || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("late PC response rewrote newer phone metadata")
	}
	eventPath := filepath.Join(base, "events", pc.RequestID+".json")
	eventJSON, err := os.ReadFile(eventPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored do.AIStudyTurn
	if json.Unmarshal(eventJSON, &stored) != nil || stored.Question != pc.Question || stored.Answer != pc.Answer {
		t.Fatal("full late question/answer lost or truncated")
	}
	commit, err := os.ReadFile(filepath.Join(base, "committed", pc.RequestID+".txt"))
	digest := sha256.Sum256(eventJSON)
	if err != nil || string(commit) != hex.EncodeToString(digest[:]) {
		t.Fatalf("late event commit missing: %v", err)
	}
	pc.CompletedAt = pc.CompletedAt.Add(time.Hour)
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, pc, 1) }); err != nil {
		t.Fatalf("time-only late retry: %v", err)
	}
	retryJSON, err := os.ReadFile(eventPath)
	if err != nil || !bytes.Equal(eventJSON, retryJSON) || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("late retry changed stored event or current state")
	}
	pc.Answer = "不同历史答案"
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, pc, 1) }); err == nil {
		t.Fatal("different content overwrote late event")
	}
	if !reflect.DeepEqual(before, readStudyTest(t, NewAIStudyMemoryFileRepo(directory), 1, studyTestKey)) {
		t.Fatal("restart did not preserve newer current state")
	}
	finalEvent, err := os.ReadFile(eventPath)
	if err != nil || !bytes.Equal(eventJSON, finalEvent) {
		t.Fatal("conflicting late retry changed durable event")
	}
}

func TestStudyMemoryFileLateEventCannotBecomeCurrentAndFutureBaseCannotWrite(t *testing.T) {
	r := NewAIStudyMemoryFileRepo(t.TempDir())
	saveStudyTest(t, r, "save_request_00000001", 0, "完整归档")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	phone, pc := studyTestTurn(1), studyTestTurn(2)
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, phone, 1) }); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, pc, 1) }); err != nil {
		t.Fatal(err)
	}
	before := readStudyTest(t, r, 1, studyTestKey)
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, pc, 2) }); err != nil || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatalf("old committed late event reentered current: %v", err)
	}
	next := studyTestTurn(3)
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, next, 3) }); err == nil {
		t.Fatal("future base revision accepted")
	}
	if !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
		t.Fatal("future base revision changed metadata")
	}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error { return domain.AppendTurnAtRevision(st, access, next, 2) }); err != nil {
		t.Fatal(err)
	}
	after := readStudyTest(t, r, 1, studyTestKey)
	if after.Revision != 3 || len(after.RecentTurns) != 2 || after.RecentTurns[1].RequestID != next.RequestID || !strings.Contains(after.PendingQuestion, next.Answer) {
		t.Fatal("new equal-base turn failed to advance normally")
	}
}

func TestStudyMemoryFileArchiveOnlyRejectsHiddenMetadataChanges(t *testing.T) {
	for _, field := range []string{"summary", "progress", "pending", "recent", "revision", "updated", "receipt", "archive"} {
		t.Run(field, func(t *testing.T) {
			directory := t.TempDir()
			r := NewAIStudyMemoryFileRepo(directory)
			saveStudyTest(t, r, "save_request_00000001", 0, "完整归档")
			before := readStudyTest(t, r, 1, studyTestKey)
			domain := domainservice.NewAIStudyMemoryDomainService()
			turn := studyTestTurn(1)
			err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
				if err := domain.AppendTurnAtRevision(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, turn, 0); err != nil {
					return err
				}
				switch field {
				case "summary":
					st.Summary = "夹带摘要"
				case "progress":
					st.Progress = "夹带进度"
				case "pending":
					st.PendingQuestion = "旧题覆盖新题"
				case "recent":
					st.RecentTurns = []do.AIStudyTurn{turn}
				case "revision":
					st.Revision++
				case "updated":
					st.UpdatedAt = st.UpdatedAt.Add(time.Hour)
				case "receipt":
					st.LastSaveRequestID = "save_request_00000002"
				case "archive":
					st.Archive = "夹带归档覆盖"
				}
				return nil
			})
			if err == nil || !reflect.DeepEqual(before, readStudyTest(t, r, 1, studyTestKey)) {
				t.Fatal("archive-only write changed current metadata")
			}
			path := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "events", turn.RequestID+".json")
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("invalid mixed write published an event")
			}
		})
	}
}
