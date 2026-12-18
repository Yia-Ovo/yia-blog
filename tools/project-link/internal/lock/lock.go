package lock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"yia-link/internal/protocol"
)

// ErrLockHeld 表示同一 (ProjectID, WorkspaceID) 已有另一活跃写者持有 OS 级独占锁。
var ErrLockHeld = errors.New("workspace single-writer lock already held")

// Manager 在 <stateDir>/locks/ 下按 (ProjectID, WorkspaceID) 粒度管理 OS 级非阻塞独占锁。
// 进程异常崩溃或被强杀时，操作系统内核会自动回收文件句柄并释放锁，杜绝残留 PID 死锁。
type Manager struct {
	dir string
}

// Handle 表示已持有的单写者锁句柄；Release 可幂等重复调用。
type Handle struct {
	mu       sync.Mutex
	file     *os.File
	path     string
	released bool
}

// NewManager 创建单写者锁管理器。
func NewManager(stateDir string) (*Manager, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return nil, errors.New("state dir is required for lock manager")
	}
	lockDir := filepath.Join(stateDir, "locks")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	return &Manager{dir: lockDir}, nil
}

// LockPath 返回指定项目与工作区对应的锁文件路径（严格防路径穿越）。
func (m *Manager) LockPath(projectID, workspaceID string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	workspaceID = strings.TrimSpace(workspaceID)
	if projectID == "" || protocol.ContainsLocalPathPattern(projectID) {
		return "", fmt.Errorf("invalid project_id %q for lock", projectID)
	}
	if !protocol.IsValidWorkspaceID(workspaceID) {
		return "", fmt.Errorf("invalid workspace_id %q for lock", workspaceID)
	}
	fileName := fmt.Sprintf("%s__%s.lock", projectID, workspaceID)
	return filepath.Join(m.dir, fileName), nil
}

// Acquire 尝试获取 (ProjectID, WorkspaceID) 的非阻塞独占 OS 锁；冲突时立即返回 ErrLockHeld。
func (m *Manager) Acquire(projectID, workspaceID string) (*Handle, error) {
	lockPath, err := m.LockPath(projectID, workspaceID)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := tryLockFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &Handle{
		file: f,
		path: lockPath,
	}, nil
}

// Path 返回锁文件路径。
func (h *Handle) Path() string {
	if h == nil {
		return ""
	}
	return h.path
}

// Release 释放 OS 锁并关闭底层文件句柄（幂等安全）。
func (h *Handle) Release() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released || h.file == nil {
		return nil
	}
	h.released = true
	unlockErr := unlockFile(h.file)
	closeErr := h.file.Close()
	h.file = nil
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
