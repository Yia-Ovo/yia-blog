package service

import (
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type cancelWriteFailureRepo struct{ inner *infrarepo.AIBridgeFileRepo }

func (r *cancelWriteFailureRepo) Update(ctx context.Context, id uint64, change func(*do.AIBridgeState) error) error {
	return r.inner.Update(ctx, id, func(state *do.AIBridgeState) error {
		if err := change(state); err != nil {
			return err
		}
		return errors.New("synthetic persistence failure")
	})
}

func TestBridgeCancelAppDoesNotReportSuccessBeforePersistence(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	repository := infrarepo.NewAIBridgeFileRepo(directory)
	admins := &aiGeneralAdmins{}
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(admins), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, nil, nil, nil, true, "", 50)
	job := do.AIBridgeJob{ID: "cancel-request-01", ThreadID: "thread-00000000001", Status: "queued", Content: "original", CreatedAt: time.Now()}
	if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error { state.Jobs = []do.AIBridgeJob{job}; return nil }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "admin-1.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	app.ConfigureBridge(&cancelWriteFailureRepo{inner: repository})
	result, err := app.CancelBridge(ctx, AIBridgeCancelCommand{AdminID: 1, ThreadID: job.ThreadID, JobIDs: []string{job.ID}})
	if err == nil || result != nil {
		t.Fatal("failed persistence reported cancellation", result, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed cancellation modified stored job", err)
	}
	app.ConfigureBridge(repository)
	result, err = app.CancelBridge(ctx, AIBridgeCancelCommand{AdminID: 1, ThreadID: job.ThreadID, JobIDs: []string{job.ID}})
	if err != nil || len(result.CancelledIDs) != 1 || result.Jobs[0].Content != job.Content || result.Jobs[0].Status != "cancelled" {
		t.Fatal("persisted cancellation missing", result, err)
	}
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if result, err := app.CancelBridge(cancelledCtx, AIBridgeCancelCommand{AdminID: 1, ThreadID: job.ThreadID, JobIDs: []string{job.ID}}); err == nil || result != nil {
		t.Fatal("cancelled context reported success")
	}
	if result, err := app.CancelBridge(ctx, AIBridgeCancelCommand{AdminID: 2, ThreadID: job.ThreadID, JobIDs: []string{job.ID}}); err == nil || result != nil {
		t.Fatal("ordinary admin cancelled another owner's queue")
	}
}
