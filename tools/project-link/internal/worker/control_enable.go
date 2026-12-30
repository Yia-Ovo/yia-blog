package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type EnableInput struct {
	LinkID           string `json:"link_id,omitempty"`
	ProjectID        string `json:"project_id"`
	WorkspacePath    string `json:"workspace_path"`
	WorkspaceLabel   string `json:"workspace_label,omitempty"`
	Engine           string `json:"engine"`
	NativeSessionID  string `json:"native_session_id"`
	AllowSolFallback *bool  `json:"allow_sol_fallback,omitempty"`
	HistoryAnchor    string `json:"history_anchor,omitempty"`
}

// EnableResult 仅输出逻辑标识，严禁将本机路径暴露到远端或对外结果。
type EnableResult struct {
	LinkID          string                `json:"link_id"`
	ProjectID       string                `json:"project_id"`
	WorkspaceID     string                `json:"workspace_id"`
	WorkspaceLabel  string                `json:"workspace_label"`
	Engine          string                `json:"engine"`
	NativeSessionID string                `json:"native_session_id"`
	InstanceID      string                `json:"instance_id"`
	Enabled         bool                  `json:"enabled"`
	SwitchEpoch     uint64                `json:"switch_epoch"`
	WriterState     string                `json:"writer_state"`
	Capabilities    protocol.Capabilities `json:"capabilities"`
	SyncedToServer  bool                  `json:"synced_to_server"`
	LastLedgerSeq   uint64                `json:"last_ledger_seq"`
	LedgerDigest    string                `json:"ledger_digest,omitempty"`
}

func (c *Controller) Enable(ctx context.Context, in EnableInput) (EnableResult, error) {
	engine, err := protocol.NormalizeEngine(in.Engine)
	if err != nil {
		return EnableResult{}, err
	}
	sessionID := strings.TrimSpace(in.NativeSessionID)
	if !protocol.IsValidNativeSessionID(sessionID) {
		return EnableResult{}, fmt.Errorf("invalid native_session_id %q", in.NativeSessionID)
	}
	anchor, err := ledger.SanitizeTranscriptAnchor(in.HistoryAnchor)
	if err != nil {
		return EnableResult{}, err
	}
	wsInfo, err := c.cfg.Registry.Resolve(in.ProjectID, in.WorkspacePath, in.WorkspaceLabel)
	if err != nil {
		return EnableResult{}, err
	}

	// 单写者 OS 锁校验：确保同一 (ProjectID, WorkspaceID) 无第二个活跃控制进程。
	// HoldLock=true 时仅在 Register 与 Store.Update 全部成功后才保留本次新获取的锁，失败路径必须立即回滚释放。
	var newlyAcquired *lock.Handle
	commitLock := false
	defer func() {
		if newlyAcquired != nil && !commitLock {
			_ = newlyAcquired.Release()
		}
	}()
	if c.cfg.LockManager != nil {
		c.mu.Lock()
		_, alreadyHeld := c.locks[wsInfo.WorkspaceID]
		c.mu.Unlock()
		if !alreadyHeld {
			handle, lockErr := c.cfg.LockManager.Acquire(wsInfo.ProjectID, wsInfo.WorkspaceID)
			if lockErr != nil {
				return EnableResult{}, lockErr
			}
			newlyAcquired = handle
		}
	}

	// 检查本地是否已存在同工作区其他会话的活跃绑定。
	st, err := c.cfg.Store.Load()
	if err != nil {
		return EnableResult{}, err
	}
	var existing *state.Binding
	if b, ok := st.FindActiveBindingByWorkspace(wsInfo.WorkspaceID); ok {
		if b.Engine != engine || b.NativeSessionID != sessionID {
			return EnableResult{}, errors.New("workspace already has an active binding for another session")
		}
		copied := b
		existing = &copied
	}

	linkID := strings.TrimSpace(in.LinkID)
	instanceID := ""
	switchEpoch := uint64(1)
	if existing != nil {
		if linkID == "" {
			linkID = existing.LinkID
		}
		instanceID = existing.InstanceID
		switchEpoch = existing.SwitchEpoch
	} else {
		if linkID == "" {
			linkID, err = protocol.GenerateID("lnk")
			if err != nil {
				return EnableResult{}, err
			}
		} else if !protocol.IsValidProjectLinkID(linkID) {
			return EnableResult{}, fmt.Errorf("invalid link_id %q", linkID)
		}
		instanceID, err = protocol.GenerateID("inst")
		if err != nil {
			return EnableResult{}, err
		}
	}

	caps := protocol.DefaultCapabilitiesForEngine(engine)
	allowFallback := true
	if in.AllowSolFallback != nil {
		allowFallback = *in.AllowSolFallback
	}
	writerState := protocol.WriterIdle
	synced := false

	if c.cfg.Client != nil {
		view, regErr := c.cfg.Client.Register(ctx, protocol.RegisterReq{
			LinkID:           linkID,
			ProjectID:        wsInfo.ProjectID,
			WorkspaceID:      wsInfo.WorkspaceID,
			WorkspaceLabel:   wsInfo.WorkspaceLabel,
			Engine:           engine,
			NativeSessionID:  sessionID,
			InstanceID:       instanceID,
			AllowSolFallback: &allowFallback,
			Capabilities:     caps,
			HistoryAnchor:    anchor,
		})
		if regErr != nil {
			return EnableResult{}, regErr
		}
		linkID = view.LinkID
		switchEpoch = view.SwitchEpoch
		writerState = view.WriterState
		allowFallback = view.AllowSolFallback
		synced = true
	}

	now := c.cfg.Now().UTC()
	localTranscript := ""
	if obs, ok := st.ObservedSessions[state.SessionKey(engine, sessionID)]; ok {
		localTranscript = obs.LocalTranscriptPath
	}

	binding := state.Binding{
		LinkID:              linkID,
		ProjectID:           wsInfo.ProjectID,
		WorkspaceID:         wsInfo.WorkspaceID,
		WorkspaceLabel:      wsInfo.WorkspaceLabel,
		LocalRoot:           wsInfo.LocalRoot,
		Engine:              engine,
		NativeSessionID:     sessionID,
		InstanceID:          instanceID,
		Enabled:             true,
		AllowSolFallback:    allowFallback,
		SwitchEpoch:         switchEpoch,
		WriterState:         writerState,
		Capabilities:        caps,
		HistoryAnchor:       anchor,
		LocalTranscriptPath: localTranscript,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if existing != nil {
		binding.CreatedAt = existing.CreatedAt
		binding.LastLedgerSeq = existing.LastLedgerSeq
		binding.LatestLedgerID = existing.LatestLedgerID
		binding.LatestLedgerDigest = existing.LatestLedgerDigest
		if binding.LocalTranscriptPath == "" {
			binding.LocalTranscriptPath = existing.LocalTranscriptPath
		}
	}

	// 开启互通时立刻采集首条增量 SessionLedger，并尽量同步服务端。
	if c.cfg.Ledger != nil {
		snap, capErr := c.cfg.Ledger.Capture(ctx, ledger.CaptureParams{
			LinkID:              binding.LinkID,
			Engine:              binding.Engine,
			NativeSessionID:     binding.NativeSessionID,
			SwitchEpoch:         binding.SwitchEpoch,
			WorkspaceRoot:       binding.LocalRoot,
			LocalTranscriptPath: binding.LocalTranscriptPath,
			TranscriptAnchor:    anchor,
			Now:                 now,
		})
		if capErr == nil && snap != nil {
			binding.LastLedgerSeq = snap.LedgerSeq
			binding.LatestLedgerID = snap.LedgerID
			binding.LatestLedgerDigest = snap.ContentSHA256
			if c.cfg.Client != nil {
				_, _ = c.cfg.Client.UploadLedger(ctx, protocol.LedgerViewToReq(binding.InstanceID, *snap))
			}
		}
	}

	if _, err := c.cfg.Store.Update(func(s *state.LocalState) error {
		s.Bindings[binding.LinkID] = binding
		return nil
	}); err != nil {
		return EnableResult{}, err
	}

	if newlyAcquired != nil && c.cfg.HoldLock {
		c.mu.Lock()
		c.locks[wsInfo.WorkspaceID] = newlyAcquired
		c.mu.Unlock()
		commitLock = true
	}

	return EnableResult{
		LinkID:          binding.LinkID,
		ProjectID:       binding.ProjectID,
		WorkspaceID:     binding.WorkspaceID,
		WorkspaceLabel:  binding.WorkspaceLabel,
		Engine:          binding.Engine,
		NativeSessionID: binding.NativeSessionID,
		InstanceID:      binding.InstanceID,
		Enabled:         binding.Enabled,
		SwitchEpoch:     binding.SwitchEpoch,
		WriterState:     binding.WriterState,
		Capabilities:    binding.Capabilities,
		SyncedToServer:  synced,
		LastLedgerSeq:   binding.LastLedgerSeq,
		LedgerDigest:    binding.LatestLedgerDigest,
	}, nil
}
