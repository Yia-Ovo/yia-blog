package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domain "blog-server/domain/service"
	infra "blog-server/infra/repo"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSharedContextKeepsNewestAndLeavesRoomForCode(t *testing.T) {
	record := &do.AISharedRecord{Context: strings.Repeat("背景", 3000)}
	for i := 0; i < 20; i++ {
		record.Messages = append(record.Messages, do.AISharedMessage{Source: "claude", Role: "assistant", Content: fmt.Sprintf("message-%02d ", i) + strings.Repeat("详情", 700)})
	}
	context := sharedContext(record)
	if !strings.Contains(context, "message-19") || !strings.Contains(context, "message-18") || strings.Contains(context, "message-06") {
		t.Fatal("newest shared history missing")
	}
	if len([]rune(context)) > 4500 {
		t.Fatal("shared excerpts consumed the project code budget")
	}
}

func TestSharedContextAnswersOnlyCurrentWebQuestion(t *testing.T) {
	d := domain.NewAIDomainService(domain.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	provider := &modelRouteProvider{captured: make(chan string, 1)}
	states := infra.NewAIStateFileRepo(t.TempDir())
	shared := infra.NewAISharedFileRepo(t.TempDir())
	app := NewAIAppService(d, states, aiTestKnowledge{}, provider, true, "default-test", 50)
	app.ConfigureGemini(provider, "gemini-test")
	app.ConfigureShared(shared)
	if err := shared.Update(context.Background(), 1, func(r *do.AISharedRecord) error {
		return d.MergeShared(r, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, []do.AISharedMessage{{ID: "claude-answer-00001", Source: "claude", Role: "assistant", Content: "上次已经讲过登录流程，下一题是 context。", CreateAt: time.Now().UTC()}}, "当前第4题", "", true)
	}); err != nil {
		t.Fatal(err)
	}
	cmd := AISendCommand{AdminID: 1, ConversationID: "shared-web-test-001", RequestID: "shared-request-001", Content: "我的新回答", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelGemini, SharedRecordID: consts.AISharedRecordID}
	result, err := app.Send(context.Background(), cmd)
	if err != nil || result.SharedRecordID != consts.AISharedRecordID {
		t.Fatal("shared model route failed", err)
	}
	select {
	case prompt := <-provider.captured:
		if !strings.Contains(prompt, "当前第4题") || !strings.Contains(prompt, "上次已经讲过") {
			t.Fatal("cross-device context missing")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("model never called")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		view, err := app.Shared(context.Background(), 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(view.Messages) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("web reply not shared")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("sync replayed old conversation")
	}
}
