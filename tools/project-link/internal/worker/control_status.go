package worker

import (
	"context"
	"sort"
	"strings"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/workspace"
)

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
