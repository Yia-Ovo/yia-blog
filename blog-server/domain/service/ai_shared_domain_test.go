package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSharedMergePreservesHistoryAndRejectsConflicts(t *testing.T) {
	s := &AIDomainService{}
	a := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	r := &do.AISharedRecord{AdminID: 1}
	m := do.AISharedMessage{ID: "codex-message-00001", Source: "codex", Role: "user", Content: "原始回答", CreateAt: time.Now().UTC()}
	if err := s.MergeShared(r, a, []do.AISharedMessage{m}, "当前第4题", "", true); err != nil {
		t.Fatal(err)
	}
	revision := r.Revision
	if err := s.MergeShared(r, a, []do.AISharedMessage{m}, "当前第4题", "", true); err != nil || r.Revision != revision {
		t.Fatal("repeated snapshot changed record", err)
	}
	if err := s.MergeShared(r, a, nil, "", "", true); err != nil || len(r.Messages) != 1 {
		t.Fatal("empty snapshot removed history")
	}
	changed := m
	changed.Content = "旧快照误覆盖"
	before := append([]do.AISharedMessage(nil), r.Messages...)
	if err := s.MergeShared(r, a, []do.AISharedMessage{changed}, "", "", true); err == nil || !reflect.DeepEqual(before, r.Messages) {
		t.Fatal("conflict replaced stored message")
	}
	if err := s.MergeShared(r, a, nil, "旧的面试进度", "", true); err == nil || r.Context != "当前第4题" {
		t.Fatal("stale context overwrote progress")
	}
}
func TestSharedOwnershipSourceAndRedaction(t *testing.T) {
	s := &AIDomainService{}
	a := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	r := &do.AISharedRecord{AdminID: 1}
	m := do.AISharedMessage{ID: "claude-message-0001", Source: "claude", Role: "assistant", Content: "secret=abcdefghijklmnopqrstuvwxyz", CreateAt: time.Now().UTC()}
	for _, wrong := range []do.AIAccess{{AdminID: 2, PrivateKnowledge: true}, {AdminID: 1}} {
		if s.MergeShared(r, wrong, []do.AISharedMessage{m}, "", "", true) == nil {
			t.Fatal("unauthorized writer")
		}
	}
	if s.MergeShared(r, a, []do.AISharedMessage{m}, "", "", false) == nil {
		t.Fatal("web spoofed desktop source")
	}
	if err := s.MergeShared(r, a, []do.AISharedMessage{m}, "", "", true); err != nil || strings.Contains(r.Messages[0].Content, "abcdefghijklmnopqrstuvwxyz") {
		t.Fatal("credential was not redacted", err)
	}
}
func TestSharedWebOrderingAndConversationBinding(t *testing.T) {
	s := &AIDomainService{}
	a := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	r := &do.AISharedRecord{AdminID: 1}
	now := time.Now().UTC()
	answer := do.AISharedMessage{ID: "web-request-000001-a", Source: "web", Role: "assistant", Content: "答", CreateAt: now}
	question := answer
	question.ID = "web-request-000001-u"
	question.Role = "user"
	question.Content = "问"
	if err := s.MergeShared(r, a, []do.AISharedMessage{answer, question}, "", "", false); err != nil || r.Messages[0].Role != "user" {
		t.Fatal("answer sorted before question", err)
	}
	state := &do.AIState{AdminID: 1}
	if err := s.BindSharedConversation(state, a, "shared-web-0000001", consts.AISharedRecordID, r); err != nil {
		t.Fatal(err)
	}
	if s.BindSharedConversation(state, a, "shared-web-0000001", "", nil) == nil {
		t.Fatal("shared history escaped through general route")
	}
}
