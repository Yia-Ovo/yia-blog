package repo

import (
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestAIBridgeVersionUpgradePreservesLegacyDeviceAndJobs(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "admin-1.json")
	now := time.Now().UTC().Truncate(time.Second)
	legacy := model.AIBridgeModel{Version: 1, AdminID: 1, PairHash: "pair-hash", PairVersion: 7, PairUntil: now.Add(time.Minute), Threads: map[string]string{"thread-00000000001": "yia-blog"}, Day: "2026-11-24", Requests: 3,
		Device: model.AIBridgeDeviceModel{ID: "device", TokenHash: "synthetic-device-hash", TokenVersion: 7, CreatedAt: now, LastSeen: now},
		Jobs:   []model.AIBridgeJobModel{{ID: "request-000000001", ThreadID: "thread-00000000001", Content: "旧电脑问题", Status: consts.AIBridgeRunning, Lease: "old-lease", TurnID: "old-turn", CreatedAt: now, UpdatedAt: now, LeaseUntil: now.Add(time.Minute)}},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	r := NewAIBridgeFileRepo(directory)
	if err = r.Update(context.Background(), 1, func(state *do.AIBridgeState) error {
		if state.Device.TokenVersion != 7 || state.Jobs[0].Lease != "old-lease" || convert.AIBridgeJobToDTO(state.Jobs[0]).Executor != consts.AIBridgeExecutorDesktop {
			t.Fatal("version-one device or desktop work changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var upgraded model.AIBridgeModel
	if err = json.Unmarshal(data, &upgraded); err != nil || upgraded.Version != consts.AIBridgeStateVersion {
		t.Fatal("version upgrade was not saved; old backend could discard API fields")
	}
	upgraded.Version = 1
	if !reflect.DeepEqual(legacy, upgraded) {
		t.Fatal("version upgrade changed existing pairing, quota or jobs")
	}
}

func TestAIBridgeSavedAnswersSurviveRollbackRestartAndConcurrentHeartbeat(t *testing.T) {
	directory := t.TempDir()
	r := NewAIBridgeFileRepo(directory)
	ctx := context.Background()
	answer := do.AIBridgeJob{ID: "request-000000001", ThreadID: "thread-00000000001", Content: "离线问题", Answer: "离线完整答案", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeCompleted, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := r.Update(ctx, 1, func(state *do.AIBridgeState) error { state.Jobs = append(state.Jobs, answer); return nil }); err != nil {
		t.Fatal(err)
	}
	r = NewAIBridgeFileRepo(directory)
	if err := r.Update(ctx, 1, func(state *do.AIBridgeState) error {
		state.Jobs[0].Answer = "discard"
		return errors.New("synthetic failure")
	}); err == nil {
		t.Fatal("failed mutation persisted")
	}
	var group sync.WaitGroup
	for range 10 {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := r.Update(ctx, 1, func(state *do.AIBridgeState) error { state.Requests++; state.Device.LastSeen = time.Now(); return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if err := r.Update(ctx, 1, func(state *do.AIBridgeState) error {
		if state.Requests != 10 || len(state.Jobs) != 1 || !reflect.DeepEqual(state.Jobs[0], answer) {
			t.Fatalf("saved answer changed: %+v", state)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAIBridgeInvalidVersionAndOwnerNeverModifyExistingFile(t *testing.T) {
	for _, test := range []struct {
		version int
		owner   uint64
	}{{consts.AIBridgeStateVersion + 1, 1}, {2, 2}} {
		directory := t.TempDir()
		path := filepath.Join(directory, "admin-1.json")
		data, err := json.Marshal(model.AIBridgeModel{Version: test.version, AdminID: test.owner, Jobs: []model.AIBridgeJobModel{{Answer: "must preserve"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		called := false
		if err = NewAIBridgeFileRepo(directory).Update(context.Background(), 1, func(*do.AIBridgeState) error { called = true; return nil }); err == nil || called {
			t.Fatal("unsupported record was accepted")
		}
		after, err := os.ReadFile(path)
		if err != nil || string(data) != string(after) {
			t.Fatal("unsupported existing state was overwritten")
		}
	}
}

func TestAIBridgeVersionTwoUpgradeRetainsAnswersAndAttachmentMetadata(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "admin-1.json")
	now := time.Now().UTC().Truncate(time.Second)
	legacy := model.AIBridgeModel{Version: 2, AdminID: 1, Device: model.AIBridgeDeviceModel{ID: "device", TokenHash: "synthetic", TokenVersion: 7}, Threads: map[string]string{"thread-00000000001": "yia-blog"}, Jobs: []model.AIBridgeJobModel{{ID: "api-request-00001", Executor: consts.AIBridgeExecutorAPI, Answer: "saved answer", Status: consts.AIBridgeCompleted}}}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file := do.AIBridgeAttachment{ID: "attachment-file01", Name: "原文件.pdf", AdminID: 1, ThreadID: "thread-00000000001", JobID: "request-file-0001", Size: 5, SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", MediaType: "application/pdf", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := NewAIBridgeFileRepo(directory).Update(context.Background(), 1, func(st *do.AIBridgeState) error {
		if st.Device.TokenVersion != 7 || st.Jobs[0].Answer != "saved answer" {
			t.Fatal("version-two state lost")
		}
		st.Device.SupportsAttachments = true
		st.Attachments = []do.AIBridgeAttachment{file}
		st.Jobs = append(st.Jobs, do.AIBridgeJob{ID: file.JobID, ThreadID: file.ThreadID, Attachments: []do.AIBridgeAttachment{file}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := NewAIBridgeFileRepo(directory).Update(context.Background(), 1, func(st *do.AIBridgeState) error {
		if !st.Device.SupportsAttachments || st.Jobs[0].Answer != "saved answer" || len(st.Attachments) != 1 || st.Attachments[0] != file || len(st.Jobs[1].Attachments) != 1 || st.Jobs[1].Attachments[0] != file {
			t.Fatal("attachment metadata changed across restart")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
