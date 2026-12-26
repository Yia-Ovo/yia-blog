package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestProjectLinkContinuationSelectsCompleteOriginalPairsWithoutRewritingOldSeed(t *testing.T) {
	ai := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	domain := NewAIProjectLinkDomainService(ai)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	stamp := time.Now().UTC()
	linkID := "original_link_000001"
	text := func(size int, tail string) string {
		return strings.Repeat("原", size-utf8.RuneCountInString(tail)) + tail
	}
	oldQuestion, oldAnswer := text(4000, "OLDER_QUESTION_END"), text(12000, "OLDER_ANSWER_END")
	question, answer := text(4000, "NEWEST_QUESTION_OPTIONS_END"), text(12000, "NEWEST_ANSWER_END")
	state := &do.ProjectLinkState{AdminID: 1, Links: []do.ProjectLink{{LinkID: linkID, AdminID: 1, ProjectID: "yia-blog", WorkspaceID: "original_workspace01", WorkspaceLabel: "original", Engine: consts.AIProjectLinkEngineCC, NativeSessionID: "original_native_session01"}}, Inputs: []do.ProjectLinkInput{{LinkID: linkID, AdminID: 1, RequestID: "original_domain_req01", Sequence: 1, Content: oldQuestion, Answer: oldAnswer, Status: consts.AIProjectLinkInputCompleted, CreatedAt: stamp, UpdatedAt: stamp}, {LinkID: linkID, AdminID: 1, RequestID: "original_domain_req02", Sequence: 2, Content: question, Answer: answer, Status: consts.AIProjectLinkInputCompleted, CreatedAt: stamp, UpdatedAt: stamp}}}
	before := *state
	before.Inputs = append([]do.ProjectLinkInput(nil), state.Inputs...)
	source, err := domain.BuildProjectLinkContinuation(state, access, linkID, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.Messages) != 2 || source.Messages[0].Content != question || source.Messages[1].Content != answer || !strings.Contains(source.Context, "已装载1完整组，未装载1组") || !reflect.DeepEqual(before, *state) {
		t.Fatal("continuation shortened a pair, selected partial older history, or mutated source")
	}
	cloud := &do.AIState{AdminID: 1}
	if err := ai.SeedProjectLinkConversation(cloud, access, "original_seed_chat01", source); err != nil {
		t.Fatal("complete assistant answer could not seed:", err)
	}
	if cloud.Conversations[0].Messages[1].Content != answer {
		t.Fatal("seeding lost full original answer")
	}
	cloud.Conversations[0].Messages[1].Content = "existing private snapshot"
	if err := ai.SeedProjectLinkConversation(cloud, access, "original_seed_chat01", source); err != nil || cloud.Conversations[0].Messages[1].Content != "existing private snapshot" {
		t.Fatal("existing saved conversation was rewritten")
	}
}
