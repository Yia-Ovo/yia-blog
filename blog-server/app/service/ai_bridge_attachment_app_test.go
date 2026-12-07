package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type attachmentTestAdmins struct {
	repo.AdminMysqlRepo
	role, status int
	version      uint64
}

func (r *attachmentTestAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	role := consts.AdminRoleNormal
	if id == 1 {
		role = r.role
	}
	if id == 3 {
		role = consts.AdminRoleSuper
	}
	return &model.AdminModel{ID: id, Role: role, Status: r.status, TokenVersion: r.version}, nil
}

func attachmentTestApp(t *testing.T) (*AIAppService, *attachmentTestAdmins, *infrarepo.AIBridgeFileRepo, *infrarepo.AIBridgeAttachmentFileRepo, string, string) {
	t.Helper()
	admins := &attachmentTestAdmins{role: consts.AdminRoleSuper, status: consts.AdminStatusEnabled}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(admins), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1, 2}}, 50)
	app := NewAIAppService(domain, nil, nil, nil, true, "", 50, infrarepo.NewAIImportFileRepo(t.TempDir()))
	stateDirectory := t.TempDir()
	state := infrarepo.NewAIBridgeFileRepo(stateDirectory)
	app.ConfigureBridge(state)
	files := infrarepo.NewAIBridgeAttachmentFileRepo(t.TempDir())
	app.ConfigureBridgeAttachments(files)
	ctx := context.Background()
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	device, err := app.RegisterBridge(ctx, pair.Code, "synthetic PC")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.BridgeHeartbeat(ctx, device.Token, true); err != nil {
		t.Fatal(err)
	}
	thread := do.AIImportedThread{ID: "thread-00000000001", Title: "files", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "user", Role: "user", Content: "original"}}}
	if err := app.SyncBridgeThread(ctx, device.Token, thread); err != nil {
		t.Fatal(err)
	}
	return app, admins, state, files, device.Token, stateDirectory
}

func TestBridgeAttachmentAppRawTransferOfflineAndAuthorization(t *testing.T) {
	app, admins, state, _, token, stateDirectory := attachmentTestApp(t)
	ctx := context.Background()
	data := []byte{0, 255, 9, 0, 42}
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-app-001", ThreadID: "thread-00000000001", Name: "原文件.docx", MediaType: "application/octet-stream", Data: data}
	for _, id := range []uint64{2, 3} {
		denied := command
		denied.AdminID = id
		if _, err := app.UploadBridgeAttachment(ctx, denied); err == nil {
			t.Fatal("ordinary or non-owner super admin uploaded")
		}
	}
	file, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil || *retry != *file {
		t.Fatal("idempotent upload changed", err)
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Attachments) != 1 {
			t.Fatal("retry duplicated registry")
		}
		st.Device.LastSeen = time.Now().Add(-time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	view, err := app.Bridge(ctx, 1)
	if err != nil || view.Online || !view.FilesEnabled {
		t.Fatal("offline capability not retained", err)
	}
	job, err := app.SendBridge(ctx, 1, "request-file-app01", command.ThreadID, "", []string{file.ID})
	if err != nil || job.Executor != consts.AIBridgeExecutorDesktop {
		t.Fatal("offline attachment routed to API", err)
	}
	if claim, err := app.ClaimBridge(ctx, token); err != nil || claim != nil {
		t.Fatal("legacy claim received attachment", err)
	}
	claim, err := app.ClaimBridge(ctx, token, true)
	if err != nil || claim == nil {
		t.Fatal("file claim failed", err)
	}
	_, got, err := app.DownloadBridgeAttachment(ctx, token, job.ID, file.ID, claim.Lease)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("raw file transfer changed bytes", err)
	}
	if _, _, err := app.DownloadBridgeAttachment(ctx, token+"bad", job.ID, file.ID, claim.Lease); err == nil {
		t.Fatal("forged device downloaded")
	}
	if _, _, err := app.DownloadBridgeAttachment(ctx, token, job.ID, file.ID, "wrong"); err == nil {
		t.Fatal("forged lease downloaded")
	}
	for _, alter := range []func(){func() { admins.role = consts.AdminRoleNormal }, func() { admins.status = consts.AdminStatusDisabled }, func() { admins.version++ }} {
		alter()
		if _, _, err := app.DownloadBridgeAttachment(ctx, token, job.ID, file.ID, claim.Lease); err == nil {
			t.Fatal("current role/status/password change did not revoke read")
		}
		admins.role, admins.status, admins.version = consts.AdminRoleSuper, consts.AdminStatusEnabled, 0
	}
	view, err = app.Bridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(view)
	if bytes.Contains(encoded, data) || bytes.Contains(encoded, []byte(base64.StdEncoding.EncodeToString(data))) || bytes.Contains(encoded, []byte(token)) || bytes.Contains(encoded, []byte(claim.Lease)) || bytes.Contains(encoded, []byte("token_hash")) {
		t.Fatal("file bytes or device lease exposed in status response")
	}
	claimJSON, err := json.Marshal(claim)
	if err != nil {
		t.Fatal(err)
	}
	stateJSON, err := os.ReadFile(filepath.Join(stateDirectory, "admin-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stored := range [][]byte{claimJSON, stateJSON} {
		if bytes.Contains(stored, data) || bytes.Contains(stored, []byte(base64.StdEncoding.EncodeToString(data))) || bytes.Contains(stored, []byte(token)) {
			t.Fatal("claim or saved state contained file bytes or a plain device token")
		}
	}
	if err := app.RevokeBridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := app.DownloadBridgeAttachment(ctx, token, job.ID, file.ID, claim.Lease); err == nil {
		t.Fatal("revoked pairing retained file read")
	}
}

func TestBridgeAttachmentAppExpiredUnboundFileIsReclaimed(t *testing.T) {
	app, _, state, files, _, _ := attachmentTestApp(t)
	ctx := context.Background()
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-old-001", ThreadID: "thread-00000000001", Name: "old.bin", Data: []byte{1}}
	if _, err := app.UploadBridgeAttachment(ctx, command); err != nil {
		t.Fatal(err)
	}
	var old do.AIBridgeAttachment
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Attachments[0].ExpiresAt = time.Now().Add(-time.Minute)
		old = st.Attachments[0]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	command.ID, command.Name = "attachment-new-001", "new.bin"
	if _, err := app.UploadBridgeAttachment(ctx, command); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Read(ctx, 1, old); !errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
		t.Fatal("expired bytes not reclaimed", err)
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Attachments) != 1 || st.Attachments[0].ID != command.ID {
			t.Fatal("expired registry not reclaimed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeAttachmentAppDisabledFileStoreCannotQueueStoredMetadata(t *testing.T) {
	app, _, state, _, _, _ := attachmentTestApp(t)
	ctx := context.Background()
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-disable1", ThreadID: "thread-00000000001", Name: "file.bin", Data: []byte{1}}
	file, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	app.ConfigureBridgeAttachments(nil)
	if _, err := app.SendBridge(ctx, 1, "request-disabled01", command.ThreadID, "read", []string{file.ID}); err == nil {
		t.Fatal("disabled file store accepted file job")
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Jobs) != 0 || st.Requests != 0 {
			t.Fatal("disabled request mutated queue or quota")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SendBridge(ctx, 1, "request-text-00001", command.ThreadID, "text remains available"); err != nil {
		t.Fatal("file setting disabled text", err)
	}
}

type cancelAfterAttachmentPut struct {
	repo.AIBridgeAttachmentRepo
	cancel context.CancelFunc
}

func (r *cancelAfterAttachmentPut) Put(ctx context.Context, id uint64, file do.AIBridgeAttachment, data []byte) error {
	if err := r.AIBridgeAttachmentRepo.Put(ctx, id, file, data); err != nil {
		return err
	}
	r.cancel()
	return nil
}

type failAttachmentMetadataCommit struct{ repo.AIBridgeRepo }

func (r *failAttachmentMetadataCommit) Update(ctx context.Context, id uint64, change func(*do.AIBridgeState) error) error {
	return r.AIBridgeRepo.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := change(st); err != nil {
			return err
		}
		return errors.New("synthetic metadata commit failure")
	})
}

func TestBridgeAttachmentAppCancellationAfterPutReclaimsUnregisteredFile(t *testing.T) {
	app, _, state, _, _, _ := attachmentTestApp(t)
	directory := t.TempDir()
	files := infrarepo.NewAIBridgeAttachmentFileRepo(directory)
	ctx, cancel := context.WithCancel(context.Background())
	app.ConfigureBridgeAttachments(&cancelAfterAttachmentPut{AIBridgeAttachmentRepo: files, cancel: cancel})
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-cancel1", ThreadID: "thread-00000000001", Name: "file.bin", Data: []byte{1}}
	if _, err := app.UploadBridgeAttachment(ctx, command); err == nil {
		t.Fatal("cancelled metadata commit succeeded")
	}
	path := filepath.Join(directory, "admin-1", command.ID+".bin")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("test did not leave post-Put orphan", err)
	}
	if err := state.Update(context.Background(), 1, func(st *do.AIBridgeState) error {
		if len(st.Attachments) != 0 {
			t.Fatal("cancelled upload registered file")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.ConfigureBridgeAttachments(files)
	if _, err := app.Bridge(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("fresh unregistered upload deleted", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Bridge(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("post-cancellation orphan retained after grace", err)
	}
}

func TestBridgeAttachmentAppMetadataFailureQuotaRecoversAfterGrace(t *testing.T) {
	app, _, state, _, _, _ := attachmentTestApp(t)
	directory := t.TempDir()
	files := infrarepo.NewAIBridgeAttachmentFileRepo(directory)
	app.ConfigureBridgeAttachments(files)
	app.ConfigureBridge(&failAttachmentMetadataCommit{AIBridgeRepo: state})
	ctx := context.Background()
	data := make([]byte, consts.AIBridgeAttachmentMaxBytes)
	command := AIBridgeAttachmentCommand{AdminID: 1, ThreadID: "thread-00000000001", Name: "file.bin", Data: data}
	for i := 0; i < 12; i++ {
		command.ID = fmt.Sprintf("orphan-file-%04d", i)
		if _, err := app.UploadBridgeAttachment(ctx, command); err == nil {
			t.Fatal("metadata failure was ignored")
		}
	}
	owner := filepath.Join(directory, "admin-1")
	entries, err := os.ReadDir(owner)
	if err != nil || len(entries) != 12 {
		t.Fatalf("expected twelve failed-commit blobs: %d %v", len(entries), err)
	}
	app.ConfigureBridge(state)
	command.ID = "attachment-after01"
	if _, err := app.UploadBridgeAttachment(ctx, command); err == nil {
		t.Fatal("fresh orphan quota was bypassed")
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, entry := range entries {
		if err := os.Chtimes(filepath.Join(owner, entry.Name()), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.UploadBridgeAttachment(ctx, command); err != nil {
		t.Fatal("orphan quota did not recover", err)
	}
	entries, err = os.ReadDir(owner)
	if err != nil || len(entries) != 1 || entries[0].Name() != command.ID+".bin" {
		t.Fatal("orphan cleanup left old bytes or removed new upload", err)
	}
}

func TestBridgeAttachmentAppFailedMetadataCommitRetriesSameImmutableFile(t *testing.T) {
	for _, failure := range []string{"cancelled", "metadata_failure"} {
		t.Run(failure, func(t *testing.T) {
			app, _, state, _, _, _ := attachmentTestApp(t)
			directory := t.TempDir()
			files := infrarepo.NewAIBridgeAttachmentFileRepo(directory)
			app.ConfigureBridgeAttachments(files)
			ctx := context.Background()
			if failure == "cancelled" {
				cancelled, cancel := context.WithCancel(ctx)
				defer cancel()
				ctx = cancelled
				app.ConfigureBridgeAttachments(&cancelAfterAttachmentPut{AIBridgeAttachmentRepo: files, cancel: cancel})
			} else {
				app.ConfigureBridge(&failAttachmentMetadataCommit{AIBridgeRepo: state})
			}
			data := []byte{0, 255, 42, 9, 1}
			command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-retry01", ThreadID: "thread-00000000001", Name: "file.bin", Data: data}
			if _, err := app.UploadBridgeAttachment(ctx, command); err == nil {
				t.Fatal("failed metadata commit succeeded")
			}
			path := filepath.Join(directory, "admin-1", command.ID+".bin")
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal("post-Put file missing", err)
			}
			if err := state.Update(context.Background(), 1, func(st *do.AIBridgeState) error {
				if len(st.Attachments) != 0 {
					t.Fatal("failed upload registered metadata")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			app.ConfigureBridge(state)
			app.ConfigureBridgeAttachments(files)
			changed := command
			changed.Data = []byte{1, 2, 3, 4, 5}
			if _, err := app.UploadBridgeAttachment(context.Background(), changed); err == nil {
				t.Fatal("retry replaced an unregistered immutable file")
			}
			file, err := app.UploadBridgeAttachment(context.Background(), command)
			if err != nil || file.ID != command.ID {
				t.Fatal("same-file retry did not register", err)
			}
			if err := state.Update(context.Background(), 1, func(st *do.AIBridgeState) error {
				if len(st.Attachments) != 1 || st.Attachments[0].ID != file.ID {
					t.Fatal("retry duplicated or lost registry")
				}
				got, err := files.Read(context.Background(), 1, st.Attachments[0])
				if err != nil || !bytes.Equal(got, data) {
					t.Fatal("retry changed original bytes", err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) {
				t.Fatal("same-file retry republished the blob", err)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 || entries[0].Name() != command.ID+".bin" {
				t.Fatal("same-file retry duplicated physical files", err)
			}
		})
	}
}

func TestBridgeAttachmentAppSharesCleanupBudgetBetweenRegistryAndOrphans(t *testing.T) {
	app, _, state, _, _, _ := attachmentTestApp(t)
	directory := t.TempDir()
	app.ConfigureBridgeAttachments(infrarepo.NewAIBridgeAttachmentFileRepo(directory))
	ctx := context.Background()
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-expired1", ThreadID: "thread-00000000001", Name: "file.bin", Data: []byte{1}}
	if _, err := app.UploadBridgeAttachment(ctx, command); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Attachments[0].ExpiresAt = old
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	owner := filepath.Join(directory, "admin-1")
	for i := 0; i < 20; i++ {
		path := filepath.Join(owner, fmt.Sprintf("unregistered-%04d.bin", i))
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.Bridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(owner)
	if err != nil || len(entries) != 21-consts.AIBridgeAttachmentCleanupMaxRecords {
		t.Fatalf("one request did not share the sixteen-file cleanup budget: %d %v", len(entries), err)
	}
	if _, err := os.Stat(filepath.Join(owner, command.ID+".bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired registered file retained", err)
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Attachments) != 0 {
			t.Fatal("expired registry retained")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeAttachmentAppPreservesOldFileWhileBoundJobIsRunning(t *testing.T) {
	app, _, state, _, token, _ := attachmentTestApp(t)
	directory := t.TempDir()
	files := infrarepo.NewAIBridgeAttachmentFileRepo(directory)
	app.ConfigureBridgeAttachments(files)
	ctx := context.Background()
	data := []byte{0, 255, 7}
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-active1", ThreadID: "thread-00000000001", Name: "file.bin", Data: data}
	file, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	job, err := app.SendBridge(ctx, 1, "request-active001", command.ThreadID, "read the file", []string{file.ID})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := app.ClaimBridge(ctx, token, true)
	if err != nil || claim == nil {
		t.Fatal("file job was not claimed", err)
	}
	if err := app.ReportBridge(ctx, token, AIBridgeReportCommand{ID: job.ID, Lease: claim.Lease, Phase: consts.AIBridgeRunning}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	var stored do.AIBridgeAttachment
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Attachments[0].ExpiresAt = old
		st.Jobs[0].Attachments[0].ExpiresAt = old
		stored = st.Attachments[0]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "admin-1", file.ID+".bin")
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Bridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if got, err := files.Read(ctx, 1, stored); err != nil || !bytes.Equal(got, data) {
		t.Fatal("running task lost old file bytes", err)
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Attachments) != 1 || len(st.Jobs[0].Attachments) != 1 || st.Jobs[0].Status != consts.AIBridgeRunning {
			t.Fatal("running task lost attachment registry")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.ReportBridge(ctx, token, AIBridgeReportCommand{ID: job.ID, Lease: claim.Lease, Phase: consts.AIBridgeCompleted}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Bridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("terminal expired task retained bytes", err)
	}
}
