package worker

import (
	"context"
	"fmt"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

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
