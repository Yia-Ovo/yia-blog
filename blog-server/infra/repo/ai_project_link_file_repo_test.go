package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAIProjectLinkFileRepoAtomicRoundTripAndVersionValidation(t *testing.T) {
	dir := t.TempDir()
	repository := NewAIProjectLinkFileRepo(dir)
	ctx := context.Background()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	reviewedAt := now.Add(5 * time.Minute)
	stopConfirmedAt := now.Add(10 * time.Minute)
	disabledAt := now.Add(15 * time.Minute)

	// 1. 写入完整 Version=1 状态并验证往返一致与无临时文件残留
	err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		st.Links = append(st.Links, do.ProjectLink{
			LinkID:               "lnk_0000000000000001",
			AdminID:              1,
			ProjectID:            "yia-blog",
			WorkspaceID:          "ws-yia-blog-main",
			WorkspaceLabel:       "yia-blog (main)",
			Engine:               consts.AIProjectLinkEngineCC,
			NativeSessionID:      "sess-cc-00000001",
			InstanceID:           "inst_000000000000001",
			DeviceID:             "dev-000000000001",
			Enabled:              false,
			SwitchEpoch:          2,
			LastAcceptedSequence: 3,
			WriterState:          consts.AIProjectLinkWriterIdle,
			AllowSolFallback:     true,
			Capabilities: do.ProjectLinkCapabilities{
				Protocol:               consts.AIProjectLinkProtocolStreamJSON,
				SupportsResume:         true,
				SupportsInterrupt:      true,
				SupportsAttachments:    true,
				SupportsRemoteApproval: false,
			},
			HistoryAnchor:   "turn-0001",
			LastLedgerSeq:   1,
			CreatedAt:       now,
			UpdatedAt:       now,
			LastHeartbeatAt: now,
			DisabledAt:      &disabledAt,
		})
		st.Inputs = append(st.Inputs, do.ProjectLinkInput{
			RequestID:       "req_0000000000000001",
			LinkID:          "lnk_0000000000000001",
			AdminID:         1,
			SwitchEpoch:     1,
			Sequence:        1,
			Source:          consts.AIProjectLinkSourceMobile,
			Engine:          consts.AIProjectLinkEngineCC,
			NativeSessionID: "sess-cc-00000001",
			Content:         "run tests",
			AttachmentIDs:   []string{"att_0000000000000001"},
			Status:          consts.AIProjectLinkInputUncertain,
			Lease:           "lse_secret_000000001",
			LeaseUntil:      now.Add(2 * time.Minute),
			Message:         "timeout",
			ReviewedAt:      &reviewedAt,
			CreatedAt:       now,
			UpdatedAt:       now,
		})
		st.Handoffs = append(st.Handoffs, do.ProjectLinkHandoff{
			HandoffID:                 "ho_00000000000000001",
			LinkID:                    "lnk_0000000000000001",
			AdminID:                   1,
			FromEpoch:                 1,
			ToEpoch:                   2,
			FromEngine:                consts.AIProjectLinkEngineCC,
			FromSessionID:             "sess-cc-00000001",
			ToEngine:                  consts.AIProjectLinkEngineSol,
			ToSessionID:               "codex-thread-000001",
			TriggerReason:             consts.AIProjectLinkTriggerUserManual,
			Stage:                     consts.AIProjectLinkHandoffActivated,
			StopConfirmedAt:           &stopConfirmedAt,
			StopConfirmedByInstanceID: "inst_000000000000001",
			LedgerID:                  "ldg_0000000000000001",
			LedgerDigest:              strings.Repeat("a", 64),
			CreatedAt:                 now,
			UpdatedAt:                 now,
		})
		st.Ledgers = append(st.Ledgers, do.SessionLedger{
			LedgerID:        "ldg_0000000000000001",
			LinkID:          "lnk_0000000000000001",
			Engine:          consts.AIProjectLinkEngineCC,
			NativeSessionID: "sess-cc-00000001",
			SwitchEpoch:     1,
			LedgerSeq:       1,
			CapturedAt:      now,
			GitHead:         "abcdef123456",
			GitBranch:       "main",
			VerifiedCommands: []do.LedgerCommandRecord{
				{Command: "go test ./...", ExitCode: 0, Summary: "ok", ExecutedAt: now},
			},
			UserDecisions:    []string{"keep DDD boundaries"},
			TranscriptAnchor: "line:42",
			ContentSHA256:    strings.Repeat("a", 64),
		})
		return nil
	})
	if err != nil {
		t.Fatalf("initial atomic write failed: %v", err)
	}

	// 验证落盘版本字段与无残留临时文件
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "admin-1.json" {
		t.Fatalf("unexpected files in repo dir (temp file leaked?): %v", entries)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "admin-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var diskHeader struct {
		Version int    `json:"version"`
		AdminID uint64 `json:"admin_id"`
	}
	if err := json.Unmarshal(raw, &diskHeader); err != nil || diskHeader.Version != 1 || diskHeader.AdminID != 1 {
		t.Fatalf("unexpected versioned header on disk: %+v err=%v", diskHeader, err)
	}

	// 2. 读回校验全部字段往返一致，且只读回调不重写文件
	if err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		if st.Version != 1 || st.AdminID != 1 || len(st.Links) != 1 || len(st.Inputs) != 1 || len(st.Handoffs) != 1 || len(st.Ledgers) != 1 {
			t.Fatalf("round-trip counts mismatch: %+v", st)
		}
		if st.Links[0].DisabledAt == nil || !st.Links[0].DisabledAt.Equal(disabledAt) ||
			st.Inputs[0].ReviewedAt == nil || !st.Inputs[0].ReviewedAt.Equal(reviewedAt) ||
			st.Handoffs[0].StopConfirmedAt == nil || !st.Handoffs[0].StopConfirmedAt.Equal(stopConfirmedAt) ||
			st.Ledgers[0].VerifiedCommands[0].Command != "go test ./..." {
			t.Fatalf("round-trip field mismatch: %+v", st)
		}
		return nil
	}); err != nil {
		t.Fatalf("read-back failed: %v", err)
	}

	// 3. 回调失败不落盘
	sentinel := errors.New("abort write")
	if err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		st.Links = nil
		return sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		if len(st.Links) != 1 {
			t.Fatalf("aborted callback mutated disk state: %+v", st.Links)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 4. 拒绝非法版本或篡改的 AdminID
	badVersionPath := filepath.Join(dir, "admin-2.json")
	if err := os.WriteFile(badVersionPath, []byte(`{"version":99,"admin_id":2,"links":[],"inputs":[],"handoffs":[],"ledgers":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := repository.Update(ctx, 2, func(st *do.ProjectLinkState) error { return nil }); err == nil {
		t.Fatal("expected unsupported version file to be rejected")
	}
	badOwnerPath := filepath.Join(dir, "admin-3.json")
	if err := os.WriteFile(badOwnerPath, []byte(`{"version":1,"admin_id":999,"links":[],"inputs":[],"handoffs":[],"ledgers":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := repository.Update(ctx, 3, func(st *do.ProjectLinkState) error { return nil }); err == nil {
		t.Fatal("expected mismatched admin_id file to be rejected")
	}
}

func TestAIProjectLinkFileRepoConcurrentUpdates(t *testing.T) {
	dir := t.TempDir()
	repository := NewAIProjectLinkFileRepo(dir)
	ctx := context.Background()

	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
				st.Inputs = append(st.Inputs, do.ProjectLinkInput{
					RequestID: "req_concurrent_" + string(rune('a'+idx)) + "00000",
					LinkID:    "lnk_0000000000000001",
					AdminID:   1,
					Sequence:  uint64(len(st.Inputs) + 1),
					Content:   "concurrent",
					Status:    consts.AIProjectLinkInputQueued,
				})
				return nil
			})
			if err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent update failed: %v", err)
	}

	if err := repository.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		if len(st.Inputs) != workers {
			t.Fatalf("expected %d inputs after concurrent updates, got %d", workers, len(st.Inputs))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
