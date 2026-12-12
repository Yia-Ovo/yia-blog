package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestBridgeReviewPersistsOnlyMetadataAndKeepsDeviceAndTask(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	repository := infrarepo.NewAIBridgeFileRepo(directory)
	admins := &aiImportAdmins{role: consts.AdminRoleSuper, status: consts.AdminStatusEnabled}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(admins), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	knowledge := &aiNoKnowledge{}
	provider := &aiGeneralProvider{input: make(chan string, 1)}
	app := NewAIAppService(domain, nil, knowledge, provider, true, "synthetic", 50)
	app.ConfigureBridge(repository)
	now := time.Now().UTC().Round(0)
	original := do.AIBridgeJob{ID: "review-app-job-001", ThreadID: "thread-00000000001", Content: "original question", Status: consts.AIBridgeUncertain, Lease: "private-lease", TurnID: "original-turn", Message: "original diagnostic", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute), LeaseUntil: now.Add(time.Minute), Attachments: []do.AIBridgeAttachment{{ID: "attachment-review1", Name: "original.txt", AdminID: 1, JobID: "review-app-job-001", ThreadID: "thread-00000000001", Size: 12}}}
	device := do.AIBridgeDevice{ID: "original-device", LastSeen: now.Add(-time.Hour), TokenVersion: 3}
	if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
		state.Device, state.Requests, state.Jobs = device, 3, []do.AIBridgeJob{original}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	command := AIBridgeReviewCommand{AdminID: 1, JobID: original.ID}
	value, err := app.ReviewBridge(ctx, command)
	if err != nil || value.ReviewedAt == nil || value.Status != original.Status || value.Content != original.Content || value.Message != original.Message || value.TurnID != original.TurnID || !value.UpdatedAt.Equal(original.UpdatedAt) {
		t.Fatalf("review response: %+v %v", value, err)
	}
	path := filepath.Join(directory, "admin-1.json")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := infrarepo.NewAIBridgeFileRepo(directory).Update(ctx, 1, func(state *do.AIBridgeState) error {
		job := state.Jobs[0]
		if job.ReviewedAt == nil || !job.ReviewedAt.Equal(*value.ReviewedAt) {
			t.Fatal("fresh file repository lost review metadata")
		}
		job.ReviewedAt = nil
		if !reflect.DeepEqual(job, original) || !reflect.DeepEqual(state.Device, device) || state.Requests != 3 || len(state.Jobs) != 1 {
			t.Fatal("review changed original task, attachments, device or charge")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	repeated, err := app.ReviewBridge(ctx, command)
	if err != nil || !repeated.ReviewedAt.Equal(*value.ReviewedAt) {
		t.Fatal("repeat review was not idempotent", err)
	}
	second, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("repeat review rewrote state or changed original metadata", err)
	}
	var stored struct{ Version int }
	if err := json.Unmarshal(second, &stored); err != nil || stored.Version != consts.AIBridgeStateVersion {
		t.Fatal("review changed state schema version", err)
	}
	admins.role = consts.AdminRoleNormal
	if _, err := app.ReviewBridge(ctx, command); err == nil {
		t.Fatal("downgraded administrator reviewed private record")
	}
	admins.role = consts.AdminRoleSuper
	admins.status = consts.AdminStatusDisabled
	if _, err := app.ReviewBridge(ctx, command); err == nil {
		t.Fatal("disabled administrator reviewed private record")
	}
	admins.status = consts.AdminStatusEnabled
	if _, err := app.ReviewBridge(ctx, AIBridgeReviewCommand{AdminID: 2, JobID: original.ID}); err == nil {
		t.Fatal("different owner reviewed private record")
	}
	if provider.calls.Load() != 0 || knowledge.calls.Load() != 0 {
		t.Fatal("review performed model or knowledge work")
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(first, data) {
		t.Fatal("denied review changed state", err)
	}
}
