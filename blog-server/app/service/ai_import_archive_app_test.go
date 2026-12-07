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

func unarchivedImportFlag() *bool { active := false; return &active }

func TestImportedArchiveCatalogHidesOriginalAndWebCopyWithoutDeletingHistory(t *testing.T) {
	ctx := context.Background()
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(&aiImportAdmins{role: 0, status: 1}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	imports := infrarepo.NewAIImportFileRepo(t.TempDir())
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	provider := &modelRouteProvider{captured: make(chan string, 1)}
	app := NewAIAppService(domain, states, aiTestKnowledge{}, provider, true, "fixture", 50, imports)
	app.ConfigureGemini(provider, "gemini-fixture")
	app.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	device, err := app.RegisterBridge(ctx, pair.Code, "测试电脑")
	if err != nil {
		t.Fatal(err)
	}
	value := importedSample()
	if err := app.SyncBridgeThread(ctx, device.Token, value); err != nil {
		t.Fatal(err)
	}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	if err := states.Update(ctx, 1, func(state *do.AIState) error {
		if err := domain.SeedImportedConversation(state, access, "web-copy-000000001", &value); err != nil {
			return err
		}
		state.Conversations[0].ModelKey = consts.AIModelGemini
		state.Conversations = append(state.Conversations, do.AIConversation{ID: "shared-web-0000001", SharedRecordID: consts.AISharedRecordID, ContextMode: consts.AIContextProject})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	observed := value.CatalogUpdatedAt.Add(time.Minute)
	entries := []do.AIImportCatalogEntry{{ID: value.ID, Archived: true}}
	if err := app.SyncBridgeCatalog(ctx, device.Token+"wrong", entries, observed); err == nil {
		t.Fatal("forged device changed archive")
	}
	if err := app.SyncBridgeCatalog(ctx, device.Token, entries, observed); err != nil {
		t.Fatal(err)
	}
	if list, err := app.ImportedThreads(ctx, 1); err != nil || len(list) != 0 {
		t.Fatalf("archived original listed: %+v %v", list, err)
	}
	if _, err := app.ImportedThread(ctx, 1, value.ID, 0); err == nil {
		t.Fatal("archived original detail accepted")
	}
	if _, err := app.Conversation(ctx, 1, "web-copy-000000001"); err == nil {
		t.Fatal("archived web copy detail accepted")
	}
	if _, err := app.Send(ctx, AISendCommand{AdminID: 1, ConversationID: "web-copy-000000001", RequestID: "request-copy-00001", Content: "继续", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelGemini}); err == nil {
		t.Fatal("archived web copy continued")
	}
	if _, err := app.SendBridge(ctx, 1, "request-native-001", value.ID, "继续"); err == nil {
		t.Fatal("archived original continued")
	}
	if view, err := app.Bridge(ctx, 1); err != nil || len(view.ThreadIDs) != 0 {
		t.Fatalf("archived bridge ID remained: %+v %v", view, err)
	}
	if view, err := app.Overview(ctx, 1); err != nil || len(view.Conversations) != 1 || view.Conversations[0].SharedRecordID != consts.AISharedRecordID {
		t.Fatalf("archive affected independent shared chat: %+v %v", view, err)
	}
	if err := states.Update(ctx, 1, func(state *do.AIState) error {
		if len(state.Conversations) != 2 || state.Conversations[0].ModelKey != consts.AIModelGemini || state.Conversations[0].OriginImportID != value.ID {
			t.Fatal("archive deleted copy or model binding")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	legacy := value
	legacy.Archived, legacy.CatalogUpdatedAt, legacy.UpdatedAt = nil, time.Time{}, observed.Add(time.Minute)
	if err := app.SyncBridgeThread(ctx, device.Token, legacy); err != nil {
		t.Fatal(err)
	}
	stored, err := imports.Get(ctx, 1, value.ID)
	if err != nil || stored.Archived == nil || !*stored.Archived || len(stored.Messages) != 2 {
		t.Fatalf("legacy upload revived or erased history: %+v %v", stored, err)
	}
	entries[0].Archived = false
	if err := app.SyncBridgeCatalog(ctx, device.Token, entries, observed.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if list, err := app.ImportedThreads(ctx, 1); err != nil || len(list) != 1 {
		t.Fatalf("new catalog did not restore: %+v %v", list, err)
	}
	if provider.calls.Load() != 0 {
		t.Fatal("archive request called a model")
	}
	if err := app.RevokeBridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := app.SyncBridgeCatalog(ctx, device.Token, entries, observed.Add(2*time.Second)); err == nil {
		t.Fatal("revoked device changed archive")
	}
}

func TestImportedLegacyUnknownRemainsHiddenUntilCatalogArrives(t *testing.T) {
	ctx := context.Background()
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(&aiImportAdmins{role: 0, status: 1}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	imports := infrarepo.NewAIImportFileRepo(t.TempDir())
	app := NewAIAppService(domain, nil, nil, nil, true, "fixture", 50, imports)
	value := importedSample()
	value.Archived, value.CatalogUpdatedAt = nil, time.Time{}
	if err := app.SyncImportedThread(ctx, value); err != nil {
		t.Fatal(err)
	}
	if list, err := app.ImportedThreads(ctx, 1); err != nil || len(list) != 0 {
		t.Fatalf("unknown record activated: %+v %v", list, err)
	}
	if _, err := app.ImportedThread(ctx, 1, value.ID, 0); err == nil {
		t.Fatal("unknown record detail accepted")
	}
	if err := imports.UpdateCatalog(ctx, 1, []do.AIImportCatalogEntry{{ID: value.ID}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if list, err := app.ImportedThreads(ctx, 1); err != nil || len(list) != 1 {
		t.Fatalf("catalog did not activate legacy record: %+v %v", list, err)
	}
}
