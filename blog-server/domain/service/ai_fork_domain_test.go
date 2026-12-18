package service

import (
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestForkKeepsFullTextVersionAndCompleteExchanges(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	flag := false
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now()
	source := &do.AIImportedThread{AdminID: 1, ID: "source-00000000001", Title: "项目", UpdatedAt: now, Workspace: "yia-blog", Archived: &flag, CatalogUpdatedAt: now, Messages: []do.AIMessage{{ID: "old", Role: "user", Content: "旧目标"}, {ID: "question", Role: "user", Content: "最新问题"}, {ID: "long-answer", Role: "assistant", Content: strings.Repeat("长", 5000)}}}
	plan, err := s.PrepareFork(access, "snapshot-00000001", "gemini", source, now, []do.AIModelOption{{ID: "gemini"}})
	if err != nil || len(plan.Messages) != 3 || len([]rune(plan.Messages[2].Content)) != 5000 {
		t.Fatalf("full answer lost: %v %v", plan, err)
	}
	before := plan.Digest
	source.Messages[0].Content = "后来改过的目标"
	flag = true
	digest, _ := do.AIForkDigest(plan.Source)
	if digest != before || plan.Source.Messages[0].Content != "旧目标" || *plan.Source.Archived {
		t.Fatal("source mutated frozen plan")
	}
	state := &do.AIState{AdminID: 1}
	if err = s.SeedFork(state, access, "conversation-0001", "已确认目标", plan, plan.ModelKey); err != nil {
		t.Fatal(err)
	}
	if err = s.SeedFork(state, access, "conversation-0001", "已确认目标", plan, plan.ModelKey); err != nil || len(state.Conversations) != 1 {
		t.Fatal("retry recreated chat")
	}
	if err = s.SeedFork(state, access, "conversation-0001", "不同说明", plan, plan.ModelKey); err == nil {
		t.Fatal("changed retry notes accepted")
	}
}
func TestForkOversizedRoundIsOmittedWholeAndRequiresPrivateAccess(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	flag := false
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	source := &do.AIImportedThread{AdminID: 1, ID: "source-00000000001", Title: "项目", UpdatedAt: time.Now(), Workspace: "yia-blog", Archived: &flag, CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "问题"}, {ID: "a1", Role: "assistant", Content: strings.Repeat("长", 6001)}}}
	plan, err := s.PrepareFork(access, "snapshot-00000001", "default", source, time.Now(), []do.AIModelOption{{ID: "default"}})
	if err != nil || len(plan.Messages) != 0 || len(plan.Source.Messages) != 2 {
		t.Fatal("oversized exchange cut or original lost")
	}
	access.PrivateKnowledge = false
	if _, err = s.PrepareFork(access, "snapshot-00000001", "default", source, time.Now(), []do.AIModelOption{{ID: "default"}}); err == nil {
		t.Fatal("private fork allowed")
	}
}
