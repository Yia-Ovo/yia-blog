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
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBridgeCancelHTTPBatchesStatusesAndPreservesAuthority(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.AdminRepo = &attachmentHTTPAdmins{}
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)
	domain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	directory := t.TempDir()
	repository := infrarepo.NewAIBridgeFileRepo(directory)
	c.AIApp = appservice.NewAIAppService(domain, nil, nil, nil, true, "", 50)
	c.AIApp.ConfigureBridge(repository)
	now := time.Now().UTC().Round(0)
	thread := "thread-00000000001"
	original := do.AIBridgeJob{ID: "cancel-request-01", ThreadID: thread, Status: consts.AIBridgeQueued, Content: "original question", Message: "original diagnostic", CreatedAt: now, UpdatedAt: now, Attachments: []do.AIBridgeAttachment{{ID: "cancel-file-0001", Name: "original.txt", Size: 12, SHA256: "synthetic-hash"}}}
	claimed := original
	claimed.ID = "cancel-claimed-01"
	claimed.Status = consts.AIBridgeClaimed
	claimed.Lease = "private-lease"
	claimed.LeaseUntil = now.Add(-time.Minute)
	foreign := original
	foreign.ID = "cancel-foreign-01"
	foreign.ThreadID = "thread-00000000002"
	ctx := context.Background()
	for _, id := range []uint64{1, 2} {
		if err := repository.Update(ctx, id, func(state *do.AIBridgeState) error {
			state.Requests = 4
			state.Jobs = []do.AIBridgeJob{original, claimed, foreign}
			return nil
		}); err != nil {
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
	body := `{"thread_id":"` + thread + `","job_ids":["cancel-request-01","cancel-claimed-01","cancel-foreign-01","cancel-missing-01"],"admin_id":2,"status":"completed","content":"forged","lease":"forged"}`
	w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/cancel", consts.AdminTokenKey, token, body)
	var response struct{ Data dto.AIBridgeCancelView }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || code != common.OK.Code || !reflect.DeepEqual(response.Data.CancelledIDs, []string{original.ID}) || len(response.Data.Jobs) != 2 || len(response.Data.NotCancelled) != 3 {
		t.Fatal("wrong batch cancellation response", w.Body.String(), err)
	}
	if response.Data.Jobs[0].Content != original.Content || response.Data.Jobs[0].Status != consts.AIBridgeCancelled || response.Data.NotCancelled[0].Status != consts.AIBridgeClaimed || response.Data.NotCancelled[0].Reason != "claimed" || response.Data.NotCancelled[1].Reason != "not_found" {
		t.Fatal("false or cross-thread cancellation", response.Data)
	}
	if strings.Contains(w.Body.String(), "private-lease") || strings.Contains(w.Body.String(), "token_hash") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("private cancellation fields exposed")
	}
	if after, err := os.ReadFile(foreignPath); err != nil || !bytes.Equal(after, foreignBefore) {
		t.Fatal("forged admin ID changed another account")
	}
	if err := repository.Read(ctx, 1, func(state *do.AIBridgeState) error {
		if state.Requests != 4 || state.Jobs[0].Content != original.Content || !reflect.DeepEqual(state.Jobs[0].Attachments, original.Attachments) || !reflect.DeepEqual(state.Jobs[1:], []do.AIBridgeJob{claimed, foreign}) {
			t.Fatal("original records or active lease altered")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	repeatBody := `{"thread_id":"` + thread + `","job_ids":["cancel-request-01"]}`
	w, code = managementRequest(t, engine, "POST", "/admin/ai/bridge/cancel", consts.AdminTokenKey, token, repeatBody)
	var repeated struct{ Data dto.AIBridgeCancelView }
	json.Unmarshal(w.Body.Bytes(), &repeated)
	if code != common.OK.Code || len(repeated.Data.CancelledIDs) != 1 || !repeated.Data.Jobs[0].UpdatedAt.Equal(response.Data.Jobs[0].UpdatedAt) {
		t.Fatal("lost response retry changed cancellation", w.Body.String())
	}
	before, _ := os.ReadFile(filepath.Join(directory, "admin-1.json"))
	for _, bad := range []string{`{}`, `{"thread_id":"` + thread + `","job_ids":[]}`, `{"thread_id":"` + thread + `","job_ids":["cancel-request-01","cancel-request-01"]}`, `{"thread_id":"` + thread + `","job_ids":["../../other"]}`} {
		w, code = managementRequest(t, engine, "POST", "/admin/ai/bridge/cancel", consts.AdminTokenKey, token, bad)
		if code == common.OK.Code || !strings.Contains(w.Body.String(), `"data":null`) {
			t.Fatal("invalid body accepted", w.Body.String())
		}
	}
	after, _ := os.ReadFile(filepath.Join(directory, "admin-1.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("invalid batch modified saved records")
	}
	_, code = managementRequest(t, engine, "POST", "/admin/ai/bridge/cancel", consts.AdminTokenKey, "", repeatBody)
	if code == common.OK.Code {
		t.Fatal("anonymous cancellation accepted")
	}
	otherToken, _ := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 2})
	_, code = managementRequest(t, engine, "POST", "/admin/ai/bridge/cancel", consts.AdminTokenKey, otherToken, repeatBody)
	if code == common.OK.Code {
		t.Fatal("normal admin cancellation accepted")
	}
}
