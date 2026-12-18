package service

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"strings"
	"testing"
	"time"
)

func TestForkSnapshotSurvivesSourceUpdateAndSendRetry(t *testing.T) {
	ctx := context.Background()
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(&aiImportAdmins{role: 0, status: 1}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	provider := &aiGeneralProvider{input: make(chan string, 1)}
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, provider, true, "fixture", 50, infrarepo.NewAIImportFileRepo(t.TempDir()))
	app.ConfigureForks(infrarepo.NewAIForkFileRepo(t.TempDir()))
	source := importedSample()
	source.Messages[1].Content = "冻结前的完整回答"
	if err := app.SyncImportedThread(ctx, source); err != nil {
		t.Fatal(err)
	}
	cmd := AIForkCommand{AdminID: 1, ID: "snapshot-00000001", ImportID: source.ID, ModelKey: "default"}
	plan, err := app.PrepareFork(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	source.UpdatedAt = source.UpdatedAt.Add(time.Minute)
	source.Messages[1].Content = "后来更新的回答"
	if err = app.SyncImportedThread(ctx, source); err != nil {
		t.Fatal(err)
	}
	again, err := app.PrepareFork(ctx, cmd)
	if err != nil || again.Digest != plan.Digest || again.Messages[1].Content != "冻结前的完整回答" {
		t.Fatal("preview changed", err)
	}
	raw, err := app.ForkSource(ctx, 1, plan.ID, 0)
	if err != nil || raw.Messages[1].Content != "冻结前的完整回答" {
		t.Fatal("frozen source unavailable", err)
	}
	send := AISendCommand{AdminID: 1, ConversationID: plan.ID, RequestID: "request-000000001", ContextMode: "project", ImportID: source.ID, ForkSnapshotID: plan.ID, ForkNotes: "已确认的约束", Content: "接着解释"}
	first, err := app.Send(ctx, send)
	if err != nil || first.ForkSnapshotID != plan.ID || len(first.Messages) != 4 {
		t.Fatal("snapshot not seeded", err)
	}
	select {
	case input := <-provider.input:
		if !strings.Contains(input, "冻结前的完整回答") || strings.Contains(input, "后来更新的回答") || !strings.Contains(input, "已确认的约束") {
			t.Fatal("context differs")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fixture not called")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if retry, err := app.Send(ctx, send); err == nil && len(retry.Messages) == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retry failed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("generated twice")
	}
}
