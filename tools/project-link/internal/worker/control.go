package worker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

// ControlAPI 是 MCP Server 与离线 CLI 共用的统一控制面核心契约。
type ControlAPI interface {
	Enable(ctx context.Context, in EnableInput) (EnableResult, error)
	Disable(ctx context.Context, in DisableInput) (DisableResult, error)
	Status(ctx context.Context, in StatusInput) (StatusResult, error)
	HandoffSol(ctx context.Context, in HandoffSolInput) (HandoffSolResult, error)
	Close() error
}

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

type DisableInput struct {
	LinkID        string `json:"link_id,omitempty"`
	WorkspacePath string `json:"workspace_path,omitempty"`
}

type DisableResult struct {
	LinkID         string     `json:"link_id"`
	ProjectID      string     `json:"project_id"`
	WorkspaceID    string     `json:"workspace_id"`
	Enabled        bool       `json:"enabled"`
	DisabledAt     *time.Time `json:"disabled_at,omitempty"`
	SyncedToServer bool       `json:"synced_to_server"`
}

type StatusInput struct {
	LinkID        string `json:"link_id,omitempty"`
	WorkspacePath string `json:"workspace_path,omitempty"`
}

// BindingStatusView 为不含本机路径的安全状态视图。
type BindingStatusView struct {
	LinkID              string                `json:"link_id"`
	ProjectID           string                `json:"project_id"`
	WorkspaceID         string                `json:"workspace_id"`
	WorkspaceLabel      string                `json:"workspace_label"`
	Engine              string                `json:"engine"`
	NativeSessionID     string                `json:"native_session_id"`
	InstanceID          string                `json:"instance_id"`
	Enabled             bool                  `json:"enabled"`
	SwitchEpoch         uint64                `json:"switch_epoch"`
	WriterState         string                `json:"writer_state"`
	Capabilities        protocol.Capabilities `json:"capabilities"`
	LastLedgerSeq       uint64                `json:"last_ledger_seq"`
	LatestLedgerID      string                `json:"latest_ledger_id,omitempty"`
	LatestLedgerDigest  string                `json:"latest_ledger_digest,omitempty"`
	PendingHandoffID    string                `json:"pending_handoff_id,omitempty"`
	PendingHandoffStage string                `json:"pending_handoff_stage,omitempty"`
	LockHeldBySelf      bool                  `json:"lock_held_by_self"`
	DisabledAt          *time.Time            `json:"disabled_at,omitempty"`
}

type StatusResult struct {
	ActiveCount      int                 `json:"active_count"`
	Bindings         []BindingStatusView `json:"bindings"`
	ObservedSessions int                 `json:"observed_sessions"`
}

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

// ControllerConfig 配置 MCP 与 CLI 共用的核心控制服务。
type ControllerConfig struct {
	Registry     *workspace.Registry
	Store        *state.Store
	LockManager  *lock.Manager
	Ledger       *ledger.Manager
	Client       client.DeviceClient
	ActiveWorker *Worker
	HoldLock     bool // 长驻 MCP Server 置 true 持有单写者锁；短命 CLI 命令置 false 做探锁并释放。
	Now          func() time.Time
}

// Controller 实现 link_enable / link_disable / link_status / link_handoff_sol 统一业务逻辑。
type Controller struct {
	cfg   ControllerConfig
	mu    sync.Mutex
	locks map[string]*lock.Handle // key: workspaceID
}

// NewController 创建统一控制面服务。
func NewController(cfg ControllerConfig) (*Controller, error) {
	if cfg.Store == nil {
		return nil, errors.New("controller requires state store")
	}
	if cfg.Registry == nil {
		cfg.Registry = workspace.NewRegistry()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Controller{
		cfg:   cfg,
		locks: make(map[string]*lock.Handle),
	}, nil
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

func (c *Controller) Disable(ctx context.Context, in DisableInput) (DisableResult, error) {
	binding, err := c.resolveBinding(in.LinkID, in.WorkspacePath, true)
	if err != nil {
		return DisableResult{}, err
	}

	synced := false
	now := c.cfg.Now().UTC()
	disabledAt := &now
	if c.cfg.Client != nil {
		view, err := c.cfg.Client.Disable(ctx, protocol.DeviceDisableReq{
			LinkID:     binding.LinkID,
			InstanceID: binding.InstanceID,
		})
		if err != nil {
			return DisableResult{}, err
		}
		synced = true
		if view.DisabledAt != nil {
			disabledAt = view.DisabledAt
		}
	}

	_, err = c.cfg.Store.Update(func(s *state.LocalState) error {
		b, ok := s.Bindings[binding.LinkID]
		if !ok {
			return fmt.Errorf("binding %q not found", binding.LinkID)
		}
		b.Enabled = false
		b.WriterState = protocol.WriterOffline
		b.DisabledAt = disabledAt
		b.UpdatedAt = now
		s.Bindings[binding.LinkID] = b
		return nil
	})
	if err != nil {
		return DisableResult{}, err
	}

	c.releaseWorkspaceLock(binding.WorkspaceID)

	return DisableResult{
		LinkID:         binding.LinkID,
		ProjectID:      binding.ProjectID,
		WorkspaceID:    binding.WorkspaceID,
		Enabled:        false,
		DisabledAt:     disabledAt,
		SyncedToServer: synced,
	}, nil
}

func (c *Controller) Status(_ context.Context, in StatusInput) (StatusResult, error) {
	st, err := c.cfg.Store.Load()
	if err != nil {
		return StatusResult{}, err
	}

	filterWS := ""
	if strings.TrimSpace(in.WorkspacePath) != "" {
		canonical, err := workspace.CanonicalizeDir(in.WorkspacePath)
		if err != nil {
			return StatusResult{}, err
		}
		filterWS = workspace.ComputeWorkspaceID(canonical)
	}
	filterLink := strings.TrimSpace(in.LinkID)

	c.mu.Lock()
	heldCopy := make(map[string]bool, len(c.locks))
	for wsID := range c.locks {
		heldCopy[wsID] = true
	}
	c.mu.Unlock()

	views := make([]BindingStatusView, 0, len(st.Bindings))
	activeCount := 0
	for _, b := range st.Bindings {
		if filterLink != "" && b.LinkID != filterLink {
			continue
		}
		if filterWS != "" && b.WorkspaceID != filterWS {
			continue
		}
		if b.Enabled {
			activeCount++
		}
		views = append(views, BindingStatusView{
			LinkID:              b.LinkID,
			ProjectID:           b.ProjectID,
			WorkspaceID:         b.WorkspaceID,
			WorkspaceLabel:      b.WorkspaceLabel,
			Engine:              b.Engine,
			NativeSessionID:     b.NativeSessionID,
			InstanceID:          b.InstanceID,
			Enabled:             b.Enabled,
			SwitchEpoch:         b.SwitchEpoch,
			WriterState:         b.WriterState,
			Capabilities:        b.Capabilities,
			LastLedgerSeq:       b.LastLedgerSeq,
			LatestLedgerID:      b.LatestLedgerID,
			LatestLedgerDigest:  b.LatestLedgerDigest,
			PendingHandoffID:    b.PendingHandoffID,
			PendingHandoffStage: b.PendingHandoffStage,
			LockHeldBySelf:      heldCopy[b.WorkspaceID],
			DisabledAt:          b.DisabledAt,
		})
	}
	sort.Slice(views, func(i, j int) bool {
		return views[i].LinkID < views[j].LinkID
	})

	return StatusResult{
		ActiveCount:      activeCount,
		Bindings:         views,
		ObservedSessions: len(st.ObservedSessions),
	}, nil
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

// Close 释放当前控制器持有的全部 OS 单写者锁。
func (c *Controller) Close() error {
	c.mu.Lock()
	handles := make([]*lock.Handle, 0, len(c.locks))
	for k, h := range c.locks {
		handles = append(handles, h)
		delete(c.locks, k)
	}
	c.mu.Unlock()

	var firstErr error
	for _, h := range handles {
		if err := h.Release(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (c *Controller) releaseWorkspaceLock(workspaceID string) {
	c.mu.Lock()
	h, ok := c.locks[workspaceID]
	if ok {
		delete(c.locks, workspaceID)
	}
	c.mu.Unlock()
	if ok && h != nil {
		_ = h.Release()
	}
}

func (c *Controller) resolveBinding(linkID, workspacePath string, requireEnabled bool) (state.Binding, error) {
	st, err := c.cfg.Store.Load()
	if err != nil {
		return state.Binding{}, err
	}
	linkID = strings.TrimSpace(linkID)
	if linkID != "" {
		b, ok := st.Bindings[linkID]
		if !ok {
			return state.Binding{}, fmt.Errorf("binding %q not found", linkID)
		}
		if requireEnabled && !b.Enabled {
			return state.Binding{}, fmt.Errorf("binding %q is already disabled", linkID)
		}
		return b, nil
	}
	if strings.TrimSpace(workspacePath) != "" {
		canonical, err := workspace.CanonicalizeDir(workspacePath)
		if err != nil {
			return state.Binding{}, err
		}
		wsID := workspace.ComputeWorkspaceID(canonical)
		if b, ok := st.FindActiveBindingByWorkspace(wsID); ok {
			return b, nil
		}
		return state.Binding{}, errors.New("no active binding found for workspace")
	}

	var active []state.Binding
	for _, b := range st.Bindings {
		if b.Enabled {
			active = append(active, b)
		}
	}
	if len(active) == 1 {
		return active[0], nil
	}
	if len(active) == 0 {
		return state.Binding{}, errors.New("no active project link binding found")
	}
	return state.Binding{}, errors.New("multiple active bindings exist; specify link_id or workspace_path")
}
