package repo

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStudyMemoryFileDifferentLinksShareStableTraining(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	saveStudyTest(t, r, "save_request_00000001", 0, "第一端训练档案")
	domain := domainservice.NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.OriginLinkID = "another_link_000001"
		return domain.AppendTurn(st, access, studyTestTurn(1))
	}); err != nil {
		t.Fatal(err)
	}
	state := readStudyTest(t, r, 1, studyTestKey)
	if state.Revision != 2 || state.OriginLinkID != "another_link_000001" || state.Summary != "训练摘要" || len(state.RecentTurns) != 1 {
		t.Fatalf("new source did not continue shared study: %#v", state)
	}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.OriginLinkID = "third_link_00000001"
		_, err := domain.Save(st, access, "save_request_00000001", 0, "训练摘要", "订正进度", "当前待答题", "第一端训练档案", time.Now())
		return err
	}); err != nil {
		t.Fatalf("same save retry from another device: %v", err)
	}
	if repeated := readStudyTest(t, r, 1, studyTestKey); repeated.Revision != 2 || repeated.OriginLinkID != state.OriginLinkID {
		t.Fatal("cross-device retry modified the committed source or revision")
	}
	for _, other := range []string{"yia-blog:another-topic", "yia-project:gx-police-ai-exam"} {
		if state := readStudyTest(t, r, 1, other); state.Revision != 0 {
			t.Fatalf("distinct study inherited exam memory: %q", other)
		}
	}
	owners, err := os.ReadDir(filepath.Join(directory, "admin-1"))
	if err != nil || len(owners) != 3 {
		t.Fatalf("unexpected stable storage layout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, "admin-1", studyTestLink)); !os.IsNotExist(err) {
		t.Fatal("temporary LinkID was used as storage identity")
	}
}

func TestStudyMemoryFileCheckpointArchivesEveryNewCompletedPair(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	domain := domainservice.NewAIStudyMemoryDomainService()
	turns := []do.AIStudyTurn{studyTestTurn(0), studyTestTurn(1)}
	if err := r.Update(context.Background(), 1, studyTestKey, func(st *do.AIStudyMemory) error {
		st.OriginLinkID = studyTestLink
		_, err := domain.SaveCheckpoint(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, "save_request_00000001", 0, "摘要", "进度", "", "完整初始训练档案", turns, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	state := readStudyTest(t, r, 1, studyTestKey)
	if state.Revision != 1 || len(state.RecentTurns) != 2 || state.PendingQuestion == "" {
		t.Fatalf("initial checkpoint lost context: %#v", state)
	}
	files, err := os.ReadDir(filepath.Join(directory, "admin-1", studyStorageName(studyTestKey), "events"))
	if err != nil || len(files) != 2 {
		t.Fatalf("checkpoint did not preserve full events: %v", err)
	}
}
