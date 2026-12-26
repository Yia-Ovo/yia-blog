package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"testing"
	"time"
)

func TestProjectLinkCloudConversationContinuesAfterSourceDeleted(t *testing.T) {
	provider := &actionLateProvider{entered: make(chan struct{}, 8), release: make(chan struct{})}
	close(provider.release)
	app := newMessageActionApp(t, provider, nil)
	links := infrarepo.NewAIProjectLinkFileRepo(t.TempDir())
	linkDomain := domainservice.NewAIProjectLinkDomainService(app.domain)
	app.ConfigureProjectLinks(links, linkDomain)
	ctx := context.Background()
	now := time.Now().UTC()
	linkID := "continuation_source_link01"
	if err := links.Update(ctx, 1, func(state *do.ProjectLinkState) error {
		state.Links = []do.ProjectLink{{LinkID: linkID, AdminID: 1, ProjectID: "yia-blog", WorkspaceID: "workspace_main_0001", WorkspaceLabel: "main", Engine: consts.AIProjectLinkEngineCC, NativeSessionID: "native_session_0001", UpdatedAt: now}}
		state.Inputs = []do.ProjectLinkInput{{LinkID: linkID, AdminID: 1, RequestID: "source_completed_req01", Sequence: 1, Status: consts.AIProjectLinkInputCompleted, Content: "原项目问题", Answer: "原项目答案", CreatedAt: now.Add(-time.Minute), UpdatedAt: now}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cmd := AISendCommand{AdminID: 1, ConversationID: "continuation_cloud_chat01", RequestID: "continuation_cloud_req01", Content: "云端继续", ContextMode: consts.AIContextProject, OriginLinkID: linkID}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	first := waitAIModelTurn(t, app, cmd)
	waitMessageActionGeneration(t, app, cmd)
	if first.OriginLinkID != linkID || len(first.Messages) != 4 || first.Messages[0].Content != "原项目问题" {
		t.Fatalf("first snapshot: %+v", first)
	}
	var originalContext string
	if err := app.states.Update(ctx, 1, func(state *do.AIState) error { originalContext = state.Conversations[0].OriginLinkContext; return nil }); err != nil {
		t.Fatal(err)
	}
	access, err := app.access(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := links.Update(ctx, 1, func(state *do.ProjectLinkState) error {
		return linkDomain.DeleteLinkByAdmin(state, access, linkID, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	cmd.RequestID = "continuation_cloud_req02"
	cmd.Content = "清理原绑定后继续"
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal("saved cloud snapshot depended on deleted source:", err)
	}
	second := waitAIModelTurn(t, app, cmd)
	waitMessageActionGeneration(t, app, cmd)
	if second.OriginLinkID != linkID || len(second.Messages) != 6 || provider.calls.Load() != 2 {
		t.Fatalf("continued snapshot: %+v calls=%d", second, provider.calls.Load())
	}
	if _, err := app.Send(ctx, cmd); err != nil || provider.calls.Load() != 2 {
		t.Fatalf("same request replayed: err=%v calls=%d", err, provider.calls.Load())
	}
	forged := cmd
	forged.OriginLinkID = "different_source_link01"
	forged.RequestID = "continuation_cloud_req03"
	if _, err := app.Send(ctx, forged); err == nil {
		t.Fatal("existing conversation accepted forged source")
	}
	forged.AdminID = 2
	if _, err := app.Send(ctx, forged); err == nil {
		t.Fatal("another owner continued private conversation")
	}
	if err := app.states.Update(ctx, 1, func(state *do.AIState) error {
		c := state.Conversations[0]
		if c.OriginLinkContext != originalContext || c.OriginLinkID != linkID || len(c.Messages) != 6 {
			t.Fatal("fixed snapshot or history changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
