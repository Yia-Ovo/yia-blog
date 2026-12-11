package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAIImportedMetadataCorruptionKeepsIndependentChatAndDeniesOrigin(t *testing.T) {
	ctx := context.Background()
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(&aiImportAdmins{role: 0, status: 1}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	directory := t.TempDir()
	imports := infrarepo.NewAIImportFileRepo(directory)
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	provider := &modelRouteProvider{captured: make(chan string, 1)}
	app := NewAIAppService(domain, states, aiTestKnowledge{}, provider, true, "synthetic", 50, imports)
	bad := importedSample()
	good := bad
	good.ID = "metadata-good-0001"
	for _, value := range []do.AIImportedThread{bad, good} {
		if err := app.SyncImportedThread(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := states.Update(ctx, 1, func(state *do.AIState) error {
		if err := domain.SeedImportedConversation(state, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, "metadata-web-00001", &bad); err != nil {
			return err
		}
		state.Conversations = append(state.Conversations,
			do.AIConversation{ID: "metadata-general-01", ContextMode: consts.AIContextGeneral},
			do.AIConversation{ID: "metadata-shared-001", ContextMode: consts.AIContextProject, SharedRecordID: consts.AISharedRecordID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ImportedThreads(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "admin-1", bad.ID+".json"), []byte(`{"version":`), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := app.ImportedThreads(ctx, 1)
	if err != nil || len(list) != 1 || list[0].ID != good.ID {
		t.Fatalf("broken origin blocked valid import: %+v %v", list, err)
	}
	overview, err := app.Overview(ctx, 1)
	if err != nil || len(overview.Conversations) != 2 {
		t.Fatalf("broken origin blocked independent histories: %+v %v", overview, err)
	}
	if _, err := app.Conversation(ctx, 1, "metadata-general-01"); err != nil {
		t.Fatal("independent general chat blocked", err)
	}
	if _, err := app.Conversation(ctx, 1, "metadata-shared-001"); err != nil {
		t.Fatal("independent shared chat blocked", err)
	}
	if _, err := app.ImportedThread(ctx, 1, bad.ID, 0); err == nil {
		t.Fatal("broken origin detail accepted")
	}
	if _, err := app.Conversation(ctx, 1, "metadata-web-00001"); err == nil {
		t.Fatal("broken-origin web copy accepted")
	}
	if _, err := app.Send(ctx, AISendCommand{AdminID: 1, ConversationID: "metadata-web-00001", RequestID: "metadata-request-01", Content: "continue origin", ContextMode: consts.AIContextProject}); err == nil {
		t.Fatal("broken-origin web copy continued")
	}
	if provider.calls.Load() != 0 {
		t.Fatal("denied origin request reached even fake provider")
	}
	cmd := AISendCommand{AdminID: 1, ConversationID: "metadata-general-01", RequestID: "metadata-request-02", Content: "independent general question", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal("independent general send blocked", err)
	}
	if result := waitAIModelTurn(t, app, cmd); result.Messages[1].Status != consts.AIStatusCompleted {
		t.Fatal("independent fake-provider answer failed")
	}
	if input := <-provider.captured; !strings.Contains(input, cmd.Content) || strings.Contains(input, "JWT") || provider.calls.Load() != 1 {
		t.Fatal("general send inherited broken-origin history or repeated model call")
	}
	catalogDirectory := filepath.Join(directory, ".catalogs")
	if err := os.MkdirAll(catalogDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogDirectory, "admin-1.json"), []byte(`{"version":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Conversation(ctx, 1, cmd.ConversationID); err == nil {
		t.Fatal("corrupt permission catalog bypassed by general-chat fallback")
	}
}
