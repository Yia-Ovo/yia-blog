package service

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestBridgePairSyncQueueAndIsolation(t *testing.T) {
	ctx := context.Background()
	admins := &aiGeneralAdmins{}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(admins), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, nil, nil, nil, true, "", 50, infrarepo.NewAIImportFileRepo(t.TempDir()))
	app.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	if _, err := app.PairBridge(ctx, 2); err == nil {
		t.Fatal("normal admin paired")
	}
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := app.RegisterBridge(ctx, pair.Code, "电脑")
	if err != nil {
		t.Fatal(err)
	}
	if err = app.BridgeHeartbeat(ctx, registration.Token+"wrong"); err == nil {
		t.Fatal("forged device accepted")
	}
	v := do.AIImportedThread{ID: "thread-00000000001", Title: "项目", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "问题"}}}
	if err = app.SyncBridgeThread(ctx, registration.Token, v); err != nil {
		t.Fatal(err)
	}
	if _, err = app.SendBridge(ctx, 1, "request-000000001", v.ID, "继续"); err != nil {
		t.Fatal(err)
	}
	claim, err := app.ClaimBridge(ctx, registration.Token)
	if err != nil || claim == nil {
		t.Fatalf("claim=%v err=%v", claim, err)
	}
	if err = app.ReportBridge(ctx, registration.Token, AIBridgeReportCommand{ID: claim.Job.ID, Lease: claim.Lease, Phase: "running"}); err != nil {
		t.Fatal(err)
	}
	view, err := app.Bridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	bytes, _ := json.Marshal(view)
	if strings.Contains(string(bytes), registration.Token) || strings.Contains(string(bytes), claim.Lease) || strings.Contains(string(bytes), "token_hash") {
		t.Fatal("private device fields exposed")
	}
	if err = app.RevokeBridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err = app.BridgeHeartbeat(ctx, registration.Token); err == nil {
		t.Fatal("revoked token accepted")
	}
}
