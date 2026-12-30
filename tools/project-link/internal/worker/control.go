package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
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
