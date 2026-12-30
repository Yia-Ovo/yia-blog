package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type HandoffSolInput struct {
	LinkID        string `json:"link_id,omitempty"`
	WorkspacePath string `json:"workspace_path,omitempty"`
	HandoffID     string `json:"handoff_id"`
	LedgerID      string `json:"ledger_id,omitempty"`
	SolReady      bool   `json:"sol_ready"`
	ToSessionID   string `json:"to_session_id,omitempty"`
}

type HandoffSolResult struct {
	HandoffID       string `json:"handoff_id"`
	LinkID          string `json:"link_id"`
	Stage           string `json:"stage"`
	SwitchEpoch     uint64 `json:"switch_epoch"`
	Engine          string `json:"engine"`
	NativeSessionID string `json:"native_session_id"`
	WriterState     string `json:"writer_state"`
	LedgerID        string `json:"ledger_id,omitempty"`
	LedgerDigest    string `json:"ledger_digest,omitempty"`
	SyncedToServer  bool   `json:"synced_to_server"`
}

func (c *Controller) HandoffSol(ctx context.Context, in HandoffSolInput) (HandoffSolResult, error) {
	if !protocol.IsValidProjectLinkID(strings.TrimSpace(in.HandoffID)) {
		return HandoffSolResult{}, fmt.Errorf("invalid handoff_id %q", in.HandoffID)
	}
	binding, err := c.resolveBinding(in.LinkID, in.WorkspacePath, true)
	if err != nil {
		return HandoffSolResult{}, err
	}

	// 若当前挂载了运行中的 Worker，强制走 Worker.HandoffToSol 以先结清旧 epoch 在途任务并停止原引擎。
	if c.cfg.ActiveWorker != nil {
		wBinding, _, _ := c.cfg.ActiveWorker.Snapshot()
		if wBinding.LinkID == binding.LinkID {
			resp, err := c.cfg.ActiveWorker.HandoffToSol(ctx, HandoffStopRequest{
				HandoffID:   strings.TrimSpace(in.HandoffID),
				LedgerID:    strings.TrimSpace(in.LedgerID),
				SolReady:    in.SolReady,
				ToSessionID: strings.TrimSpace(in.ToSessionID),
			})
			if err != nil {
				return HandoffSolResult{}, err
			}
			return HandoffSolResult{
				HandoffID:       resp.Handoff.HandoffID,
				LinkID:          resp.Link.LinkID,
				Stage:           resp.Handoff.Stage,
				SwitchEpoch:     resp.Link.SwitchEpoch,
				Engine:          resp.Link.Engine,
				NativeSessionID: resp.Link.NativeSessionID,
				WriterState:     resp.Link.WriterState,
				LedgerID:        resp.Handoff.LedgerID,
				LedgerDigest:    resp.Handoff.LedgerDigest,
				SyncedToServer:  true,
			}, nil
		}
	}

	// 无运行中 Worker 时：先冻结采集 SessionLedger，再确认停写并调用 ack-stop（或离线更新本地状态）。
	ledgerID := strings.TrimSpace(in.LedgerID)
	ledgerDigest := binding.LatestLedgerDigest
	if ledgerID == "" && c.cfg.Ledger != nil {
		snap, capErr := c.cfg.Ledger.Capture(ctx, ledger.CaptureParams{
			LinkID:              binding.LinkID,
			Engine:              binding.Engine,
			NativeSessionID:     binding.NativeSessionID,
			SwitchEpoch:         binding.SwitchEpoch,
			WorkspaceRoot:       binding.LocalRoot,
			LocalTranscriptPath: binding.LocalTranscriptPath,
			Now:                 c.cfg.Now().UTC(),
		})
		if capErr == nil && snap != nil {
			ledgerID = snap.LedgerID
			ledgerDigest = snap.ContentSHA256
			binding.LastLedgerSeq = snap.LedgerSeq
			binding.LatestLedgerID = snap.LedgerID
			binding.LatestLedgerDigest = snap.ContentSHA256
			if c.cfg.Client != nil {
				if uploaded, upErr := c.cfg.Client.UploadLedger(ctx, protocol.LedgerViewToReq(binding.InstanceID, *snap)); upErr == nil && uploaded != nil {
					ledgerID = uploaded.LedgerID
					ledgerDigest = uploaded.ContentSHA256
				}
			}
		}
	}

	if in.SolReady && !protocol.IsValidNativeSessionID(strings.TrimSpace(in.ToSessionID)) {
		return HandoffSolResult{}, errors.New("valid to_session_id is required when sol_ready=true")
	}

	if c.cfg.Client != nil {
		resp, err := c.cfg.Client.AckStopHandoff(ctx, protocol.AckStopReq{
			HandoffID:   strings.TrimSpace(in.HandoffID),
			InstanceID:  binding.InstanceID,
			LedgerID:    ledgerID,
			SolReady:    in.SolReady,
			ToSessionID: strings.TrimSpace(in.ToSessionID),
		})
		if err != nil {
			return HandoffSolResult{}, err
		}
		_, _ = c.cfg.Store.Update(func(s *state.LocalState) error {
			b := s.Bindings[binding.LinkID]
			b.SwitchEpoch = resp.Link.SwitchEpoch
			b.Engine = resp.Link.Engine
			b.NativeSessionID = resp.Link.NativeSessionID
			b.WriterState = resp.Link.WriterState
			b.LastLedgerSeq = binding.LastLedgerSeq
			b.LatestLedgerID = ledgerID
			b.LatestLedgerDigest = ledgerDigest
			b.PendingHandoffID = resp.Handoff.HandoffID
			b.PendingHandoffStage = resp.Handoff.Stage
			b.UpdatedAt = c.cfg.Now().UTC()
			s.Bindings[binding.LinkID] = b
			return nil
		})
		return HandoffSolResult{
			HandoffID:       resp.Handoff.HandoffID,
			LinkID:          resp.Link.LinkID,
			Stage:           resp.Handoff.Stage,
			SwitchEpoch:     resp.Link.SwitchEpoch,
			Engine:          resp.Link.Engine,
			NativeSessionID: resp.Link.NativeSessionID,
			WriterState:     resp.Link.WriterState,
			LedgerID:        resp.Handoff.LedgerID,
			LedgerDigest:    resp.Handoff.LedgerDigest,
			SyncedToServer:  true,
		}, nil
	}

	// 离线模式本地状态机演进（与 M1 约束 B 对齐）。
	stage := protocol.HandoffWaitingSol
	nextEpoch := binding.SwitchEpoch
	nextEngine := binding.Engine
	nextSession := binding.NativeSessionID
	nextWriter := protocol.WriterOffline
	if in.SolReady {
		stage = protocol.HandoffActivated
		nextEpoch = binding.SwitchEpoch + 1
		nextEngine = protocol.EngineSol
		nextSession = strings.TrimSpace(in.ToSessionID)
		nextWriter = protocol.WriterIdle
	}
	_, err = c.cfg.Store.Update(func(s *state.LocalState) error {
		b := s.Bindings[binding.LinkID]
		b.SwitchEpoch = nextEpoch
		b.Engine = nextEngine
		b.NativeSessionID = nextSession
		b.WriterState = nextWriter
		b.LastLedgerSeq = binding.LastLedgerSeq
		b.LatestLedgerID = ledgerID
		b.LatestLedgerDigest = ledgerDigest
		b.PendingHandoffID = strings.TrimSpace(in.HandoffID)
		b.PendingHandoffStage = stage
		b.UpdatedAt = c.cfg.Now().UTC()
		s.Bindings[binding.LinkID] = b
		return nil
	})
	if err != nil {
		return HandoffSolResult{}, err
	}
	return HandoffSolResult{
		HandoffID:       strings.TrimSpace(in.HandoffID),
		LinkID:          binding.LinkID,
		Stage:           stage,
		SwitchEpoch:     nextEpoch,
		Engine:          nextEngine,
		NativeSessionID: nextSession,
		WriterState:     nextWriter,
		LedgerID:        ledgerID,
		LedgerDigest:    ledgerDigest,
		SyncedToServer:  false,
	}, nil
}
