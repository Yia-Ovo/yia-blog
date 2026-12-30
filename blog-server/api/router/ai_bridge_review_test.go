package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeReviewHTTPWhitelistsOnlyJobIDAndPreservesState(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.AdminRepo = &attachmentHTTPAdmins{}
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)
	domain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	directory := t.TempDir()
	repository := infrarepo.NewAIBridgeFileRepo(directory)
	c.AIApp = appservice.NewAIAppService(domain, nil, nil, nil, true, "synthetic", 50)
	c.AIApp.ConfigureBridge(repository)
	now := time.Now().UTC().Round(0)
	original := do.AIBridgeJob{ID: "review-http-job-01", ThreadID: "thread-00000000001", Status: consts.AIBridgeFailed, Content: "original content", Message: "original diagnostic", TurnID: "original-turn", Lease: "private-lease", Executor: consts.AIBridgeExecutorDesktop, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute)}
	ctx := context.Background()
	for _, id := range []uint64{1, 2} {
		if err := repository.Update(ctx, id, func(state *do.AIBridgeState) error { state.Jobs = []do.AIBridgeJob{original}; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	foreignPath := filepath.Join(directory, "admin-2.json")
	foreignBefore, err := os.ReadFile(foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	engine := publicTestEngine(c)
	token, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	forgedBody := `{"id":"` + original.ID + `","admin_id":2,"status":"completed","content":"forged","message":"forged","lease":"forged","turn_id":"forged","reviewed_at":"2000-01-01T00:00:00Z","updated_at":"2000-01-01T00:00:00Z"}`
	w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/review", consts.AdminTokenKey, token, forgedBody)
	var result struct{ Data dto.AIBridgeJob }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || code != common.OK.Code || result.Data.ID != original.ID || result.Data.ReviewedAt == nil || result.Data.ReviewedAt.Year() == 2000 || result.Data.Status != original.Status || result.Data.Content != original.Content || result.Data.Message != original.Message || result.Data.TurnID != original.TurnID || !result.Data.UpdatedAt.Equal(original.UpdatedAt) {
		t.Fatalf("review HTTP response changed protected fields: %s %v", w.Body.String(), err)
	}
	if strings.Contains(w.Body.String(), "private-lease") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("review response exposed lease or lacked private cache policy")
	}
	if foreignAfter, err := os.ReadFile(foreignPath); err != nil || !bytes.Equal(foreignBefore, foreignAfter) {
		t.Fatal("body-supplied admin ID changed another account", err)
	}
	if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
		job := state.Jobs[0]
		if job.Lease != original.Lease || job.ReviewedAt == nil || !job.ReviewedAt.Equal(*result.Data.ReviewedAt) || job.Status != original.Status || job.TurnID != original.TurnID || !job.UpdatedAt.Equal(original.UpdatedAt) {
			t.Fatal("HTTP review changed private task fields")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w, code = managementRequest(t, engine, "POST", "/admin/ai/bridge/review", consts.AdminTokenKey, token, `{"id":"`+original.ID+`"}`)
	var repeat struct{ Data dto.AIBridgeJob }
	if err := json.Unmarshal(w.Body.Bytes(), &repeat); err != nil || code != common.OK.Code || !repeat.Data.ReviewedAt.Equal(*result.Data.ReviewedAt) {
		t.Fatal("repeat HTTP review was not idempotent", w.Body.String(), err)
	}
	for _, badBody := range []string{`{}`, `{"id":"../../other"}`, `{"id":[]}`, `{"id":"review-missing-001"}`} {
		w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/review", consts.AdminTokenKey, token, badBody)
		if code == common.OK.Code || !strings.Contains(w.Body.String(), `"data":null`) {
			t.Fatal("invalid review body accepted", w.Body.String())
		}
	}
}
