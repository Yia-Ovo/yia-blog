package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"yia-link/internal/protocol"
)

const (
	StateVersion  = 1
	stateFileName = "state.json"
)

// Binding 保存本机某工作区对应的活跃或已关闭双端互通绑定。
// LocalRoot 与 LocalTranscriptPath 仅留存本机状态文件，严禁上传服务端。
type Binding struct {
	LinkID              string                `json:"link_id"`
	ProjectID           string                `json:"project_id"`
	WorkspaceID         string                `json:"workspace_id"`
	WorkspaceLabel      string                `json:"workspace_label"`
	LocalRoot           string                `json:"local_root"`
	Engine              string                `json:"engine"`
	NativeSessionID     string                `json:"native_session_id"`
	InstanceID          string                `json:"instance_id"`
	Enabled             bool                  `json:"enabled"`
	AllowSolFallback    bool                  `json:"allow_sol_fallback"`
	SwitchEpoch         uint64                `json:"switch_epoch"`
	WriterState         string                `json:"writer_state"`
	Capabilities        protocol.Capabilities `json:"capabilities"`
	HistoryAnchor       string                `json:"history_anchor,omitempty"`
	LastLedgerSeq       uint64                `json:"last_ledger_seq"`
	LatestLedgerID      string                `json:"latest_ledger_id,omitempty"`
	LatestLedgerDigest  string                `json:"latest_ledger_digest,omitempty"`
	LocalTranscriptPath string                `json:"local_transcript_path,omitempty"`
	PendingHandoffID    string                `json:"pending_handoff_id,omitempty"`
	PendingHandoffStage string                `json:"pending_handoff_stage,omitempty"`
	RecoveryRequestID   string                `json:"recovery_request_id,omitempty"`
	PendingFinalReport  *protocol.ReportReq   `json:"pending_final_report,omitempty"`
	CreatedAt           time.Time             `json:"created_at"`
	UpdatedAt           time.Time             `json:"updated_at"`
	DisabledAt          *time.Time            `json:"disabled_at,omitempty"`
}

// ObservedSession 由本机 Lifecycle Hooks（SessionStart / PostToolUse / Stop）增量记录，
// 原始路径仅在本机用于定位工作区与计算逻辑锚点。
type ObservedSession struct {
	Engine              string    `json:"engine"`
	NativeSessionID     string    `json:"native_session_id"`
	WorkspaceID         string    `json:"workspace_id,omitempty"`
	LocalCWD            string    `json:"local_cwd,omitempty"`
	LocalTranscriptPath string    `json:"local_transcript_path,omitempty"`
	LastEvent           string    `json:"last_event,omitempty"`
	WriterState         string    `json:"writer_state,omitempty"`
	LastUserInput       string    `json:"last_user_input,omitempty"`
	LogicalAnchor       string    `json:"logical_anchor,omitempty"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// LocalState 为本机 yia-link 状态文件顶层结构。
type LocalState struct {
	Version          int                        `json:"version"`
	Bindings         map[string]Binding         `json:"bindings"`
	ObservedSessions map[string]ObservedSession `json:"observed_sessions"`
}

// Store 负责本机私有状态目录的原子持久化（CreateTemp -> Chmod 0600 -> Sync -> Close -> Rename）。
type Store struct {
	dir string
	mu  sync.Mutex
}

// DefaultDir 返回当前用户的私有状态目录，支持通过 YIA_LINK_STATE_DIR 覆盖。
func DefaultDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("YIA_LINK_STATE_DIR")); env != "" {
		return filepath.Clean(env), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "yia-link"), nil
}

// NewStore 初始化本机状态存储目录。
func NewStore(dir string) (*Store, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve state dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	return &Store{dir: abs}, nil
}

func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) statePath() string {
	return filepath.Join(s.dir, stateFileName)
}

// Load 读取本机状态；文件不存在时返回初始化空状态。
func (s *Store) Load() (*LocalState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadUnlocked()
}

// Update 在互斥锁保护下读取、修改并原子落盘本机状态。
func (s *Store) Update(fn func(st *LocalState) error) (*LocalState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadUnlocked()
	if err != nil {
		return nil, err
	}
	if err := fn(st); err != nil {
		return nil, err
	}
	if err := AtomicWriteJSON(s.statePath(), st); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Store) loadUnlocked() (*LocalState, error) {
	path := s.statePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return newEmptyState(), nil
		}
		return nil, fmt.Errorf("read local state: %w", err)
	}
	var st LocalState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("decode local state: %w", err)
	}
	if st.Version != StateVersion {
		return nil, fmt.Errorf("unsupported local state version %d", st.Version)
	}
	if st.Bindings == nil {
		st.Bindings = make(map[string]Binding)
	}
	if st.ObservedSessions == nil {
		st.ObservedSessions = make(map[string]ObservedSession)
	}
	return &st, nil
}

func newEmptyState() *LocalState {
	return &LocalState{
		Version:          StateVersion,
		Bindings:         make(map[string]Binding),
		ObservedSessions: make(map[string]ObservedSession),
	}
}

// SessionKey 构造 ObservedSessions 索引键。
func SessionKey(engine, nativeSessionID string) string {
	return engine + ":" + nativeSessionID
}

// FindActiveBindingByWorkspace 按工作区逻辑 ID 查找当前活跃绑定。
func (st *LocalState) FindActiveBindingByWorkspace(workspaceID string) (Binding, bool) {
	for _, b := range st.Bindings {
		if b.Enabled && b.WorkspaceID == workspaceID {
			return b, true
		}
	}
	return Binding{}, false
}

// FindActiveBindingBySession 按引擎与原生会话 ID 查找当前活跃绑定。
func (st *LocalState) FindActiveBindingBySession(engine, nativeSessionID string) (Binding, bool) {
	for _, b := range st.Bindings {
		if b.Enabled && b.Engine == engine && b.NativeSessionID == nativeSessionID {
			return b, true
		}
	}
	return Binding{}, false
}

// AtomicWriteJSON 使用 CreateTemp -> Chmod 0600 -> Write -> Sync -> Close -> Rename 原子落盘 JSON。
func AtomicWriteJSON(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".yia-link-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("chmod temp file: %w", err)
		}
	} else {
		_ = tmp.Chmod(0o600)
	}

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("atomic rename to %s: %w", filepath.Base(path), err)
	}
	cleanup = false
	return nil
}
