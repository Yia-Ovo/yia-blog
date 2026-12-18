package approval

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
)

const (
	ipcDescriptorVersion = 1
	ipcHeaderSecret      = "X-Yia-Link-Secret"
	ipcPathApproval      = "/v1/approval"
	maxIPCBodyBytes      = 64 << 10
)

// Sender 抽象出站 WS 隧道发送能力，便于单测注入或绑定 *realtime.Tunnel。
type Sender interface {
	IsConnected() bool
	SendImmediate(ctx context.Context, ev realtime.Event) error
}

// IPCDescriptor 原子写入 <stateDir>/ipc/<linkID>.json（0600），供短命 Hook 进程安全发现本机 daemon。
type IPCDescriptor struct {
	Version         int       `json:"version"`
	LinkID          string    `json:"link_id"`
	Engine          string    `json:"engine"`
	NativeSessionID string    `json:"native_session_id"`
	InstanceID      string    `json:"instance_id"`
	SwitchEpoch     uint64    `json:"switch_epoch"`
	Address         string    `json:"address"`
	Secret          string    `json:"secret"`
	PID             int       `json:"pid"`
	CreatedAt       time.Time `json:"created_at"`
}

// IPCRequest 为 Hook 进程发往本机 daemon IPC 桥的脱敏审批请求。
type IPCRequest struct {
	LinkID          string    `json:"link_id"`
	Engine          string    `json:"engine"`
	NativeSessionID string    `json:"native_session_id"`
	RequestID       string    `json:"request_id,omitempty"`
	ToolName        string    `json:"tool_name"`
	ToolSummary     string    `json:"tool_summary"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// IPCResponse 为本机 daemon IPC 桥返回给 Hook 进程的审批决议。
type IPCResponse struct {
	ApprovalID string `json:"approval_id,omitempty"`
	Decision   string `json:"decision"` // allow | deny
	Reason     string `json:"reason,omitempty"`
}

// BridgeConfig 配置 daemon 侧本机回环审批 IPC 桥。
type BridgeConfig struct {
	StateDir          string
	Binding           state.Binding
	Sender            Sender
	RequestIDProvider func() string
	Now               func() time.Time
}

type pendingOutcome struct {
	decision string
	reason   string
}

// Bridge 在 127.0.0.1:0 上提供私有随机 Token 鉴权的本地审批 IPC 桥：
// Hook -> 本地 IPC -> Daemon -> WS(approval_request) -> Server -> WS(approval_decision) -> Hook。
// 任何异常、断连或超时一律 fail-closed 返回 deny。
type Bridge struct {
	cfg    BridgeConfig
	secret string

	mu       sync.Mutex
	binding  state.Binding
	listener net.Listener
	server   *http.Server
	descPath string
	closed   bool
	closedCh chan struct{}
	pending  map[string]chan pendingOutcome
}

// DescriptorPath 返回指定 linkID 对应的本地 IPC 描述文件路径。
func DescriptorPath(stateDir, linkID string) (string, error) {
	if strings.TrimSpace(stateDir) == "" {
		return "", errors.New("state dir is required")
	}
	if !protocol.IsValidProjectLinkID(linkID) {
		return "", fmt.Errorf("invalid link_id %q", linkID)
	}
	return filepath.Join(stateDir, "ipc", linkID+".json"), nil
}

// LoadDescriptor 从私有状态目录读取并校验本机回环 IPC 描述文件。
func LoadDescriptor(stateDir, linkID string) (*IPCDescriptor, error) {
	path, err := DescriptorPath(stateDir, linkID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var desc IPCDescriptor
	if err := json.Unmarshal(raw, &desc); err != nil {
		return nil, fmt.Errorf("decode ipc descriptor: %w", err)
	}
	if desc.Version != ipcDescriptorVersion || desc.LinkID != linkID || strings.TrimSpace(desc.Secret) == "" {
		return nil, errors.New("invalid ipc descriptor metadata")
	}
	if !isLoopbackAddress(desc.Address) {
		return nil, fmt.Errorf("ipc descriptor address %q is not loopback", desc.Address)
	}
	return &desc, nil
}

// NewBridge 创建本地 IPC 审批桥（调用 Start 后开始监听并写入 0600 描述文件）。
func NewBridge(cfg BridgeConfig) (*Bridge, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("approval bridge requires state dir")
	}
	if !protocol.IsValidProjectLinkID(cfg.Binding.LinkID) {
		return nil, errors.New("approval bridge requires valid link_id")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	var secretBytes [32]byte
	if _, err := rand.Read(secretBytes[:]); err != nil {
		return nil, fmt.Errorf("generate ipc secret: %w", err)
	}
	return &Bridge{
		cfg:      cfg,
		secret:   hex.EncodeToString(secretBytes[:]),
		binding:  cfg.Binding,
		closedCh: make(chan struct{}),
		pending:  make(map[string]chan pendingOutcome),
	}, nil
}

// Start 在 127.0.0.1:0 上监听并将端口与一次性随机 secret 原子写入 0600 描述文件。
func (b *Bridge) Start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errors.New("approval bridge already closed")
	}
	if b.listener != nil {
		return nil
	}

	descPath, err := DescriptorPath(b.cfg.StateDir, b.binding.LinkID)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen loopback ipc: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc(ipcPathApproval, b.handleApproval)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	b.listener = ln
	b.server = srv
	b.descPath = descPath

	if err := b.writeDescriptorLocked(); err != nil {
		_ = ln.Close()
		b.listener = nil
		b.server = nil
		return err
	}

	go func() {
		_ = srv.Serve(ln)
	}()
	return nil
}

// Address 返回实际监听的 127.0.0.1:<port> 地址（未启动时为空）。
func (b *Bridge) Address() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listener == nil {
		return ""
	}
	return b.listener.Addr().String()
}

// UpdateBinding 在切换 epoch / 引擎 / 会话后原子更新本机 IPC 描述文件。
func (b *Bridge) UpdateBinding(binding state.Binding) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.binding = binding
	if b.listener == nil || b.closed {
		return nil
	}
	return b.writeDescriptorLocked()
}

func (b *Bridge) writeDescriptorLocked() error {
	desc := IPCDescriptor{
		Version:         ipcDescriptorVersion,
		LinkID:          b.binding.LinkID,
		Engine:          b.binding.Engine,
		NativeSessionID: b.binding.NativeSessionID,
		InstanceID:      b.binding.InstanceID,
		SwitchEpoch:     b.binding.SwitchEpoch,
		Address:         b.listener.Addr().String(),
		Secret:          b.secret,
		PID:             os.Getpid(),
		CreatedAt:       b.cfg.Now().UTC(),
	}
	return state.AtomicWriteJSON(b.descPath, desc)
}

// Resolve 接收服务端经 WS 推送的 approval_decision 并唤醒对应的挂起 Hook 请求。
func (b *Bridge) Resolve(ev realtime.Event) {
	if ev.Type != realtime.EventApprovalDecision || strings.TrimSpace(ev.ApprovalID) == "" {
		return
	}
	b.mu.Lock()
	if ev.LinkID != b.binding.LinkID || ev.SwitchEpoch != b.binding.SwitchEpoch {
		b.mu.Unlock()
		return
	}
	ch, ok := b.pending[ev.ApprovalID]
	if ok {
		delete(b.pending, ev.ApprovalID)
	}
	b.mu.Unlock()

	if !ok {
		return
	}
	decision := realtime.DecisionDeny
	if strings.EqualFold(strings.TrimSpace(ev.Decision), realtime.DecisionAllow) {
		decision = realtime.DecisionAllow
	}
	select {
	case ch <- pendingOutcome{decision: decision, reason: strings.TrimSpace(ev.Reason)}:
	default:
	}
}

// FailAllPending 在 WS 隧道断连或停机时立即唤醒全部挂起审批并 fail-closed 返回 deny。
func (b *Bridge) FailAllPending(reason string) {
	if strings.TrimSpace(reason) == "" {
		reason = "realtime tunnel disconnected (fail-closed)"
	}
	b.mu.Lock()
	waiters := make([]chan pendingOutcome, 0, len(b.pending))
	for id, ch := range b.pending {
		waiters = append(waiters, ch)
		delete(b.pending, id)
	}
	b.mu.Unlock()

	for _, ch := range waiters {
		select {
		case ch <- pendingOutcome{decision: realtime.DecisionDeny, reason: reason}:
		default:
		}
	}
}

// Close 停止本地 IPC 监听、唤醒所有等待者返回 deny，并清理 <stateDir>/ipc/<linkID>.json。
func (b *Bridge) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	close(b.closedCh)
	srv := b.server
	ln := b.listener
	descPath := b.descPath
	b.server = nil
	b.listener = nil
	b.mu.Unlock()

	b.FailAllPending("yia-link daemon shutting down (fail-closed)")

	if srv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
	if descPath != "" {
		_ = os.Remove(descPath)
	}
	return nil
}

func (b *Bridge) handleApproval(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	gotSecret := strings.TrimSpace(r.Header.Get(ipcHeaderSecret))
	if len(gotSecret) != len(b.secret) || subtle.ConstantTimeCompare([]byte(gotSecret), []byte(b.secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, maxIPCBodyBytes+1))
	if err != nil || len(raw) > maxIPCBodyBytes {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "invalid ipc request body (fail-closed)"})
		return
	}
	var req IPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "malformed ipc request json (fail-closed)"})
		return
	}

	b.mu.Lock()
	binding := b.binding
	closed := b.closed
	b.mu.Unlock()

	if closed {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "daemon closing (fail-closed)"})
		return
	}
	if req.LinkID != binding.LinkID ||
		(req.Engine != "" && req.Engine != binding.Engine) ||
		(req.NativeSessionID != "" && req.NativeSessionID != binding.NativeSessionID) {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "session binding mismatch (fail-closed)"})
		return
	}

	if b.cfg.Sender == nil || !b.cfg.Sender.IsConnected() {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "realtime tunnel offline (fail-closed)"})
		return
	}

	requestID := ""
	if b.cfg.RequestIDProvider != nil {
		requestID = strings.TrimSpace(b.cfg.RequestIDProvider())
	}
	if requestID == "" {
		requestID = strings.TrimSpace(req.RequestID)
	}
	if !protocol.IsValidProjectLinkID(requestID) {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "no active in-flight request_id for remote approval (fail-closed)"})
		return
	}

	now := b.cfg.Now().UTC()
	expiresAt := req.ExpiresAt.UTC()
	if !expiresAt.After(now) {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "approval deadline already expired (fail-closed)"})
		return
	}
	maxExp := now.Add(realtime.MaxApprovalTTL - time.Second)
	if expiresAt.After(maxExp) {
		expiresAt = maxExp
	}

	safeName := realtime.SanitizeToolName(req.ToolName)
	safeSummary := realtime.SanitizeToolSummary(req.ToolSummary)
	if safeSummary == "" {
		safeSummary = safeName
	}

	approvalID, err := protocol.GenerateID("apr")
	if err != nil {
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "failed to generate approval_id (fail-closed)"})
		return
	}

	ch := make(chan pendingOutcome, 1)
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		writeIPCJSON(w, IPCResponse{Decision: realtime.DecisionDeny, Reason: "daemon closing (fail-closed)"})
		return
	}
	b.pending[approvalID] = ch
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.pending, approvalID)
		b.mu.Unlock()
	}()

	ev := realtime.Event{
		Type:        realtime.EventApprovalRequest,
		LinkID:      binding.LinkID,
		SwitchEpoch: binding.SwitchEpoch,
		TS:          now,
		RequestID:   requestID,
		ApprovalID:  approvalID,
		ToolName:    safeName,
		ToolSummary: safeSummary,
		ExpiresAt:   expiresAt,
	}

	sendCtx, sendCancel := context.WithDeadline(r.Context(), expiresAt)
	err = b.cfg.Sender.SendImmediate(sendCtx, ev)
	sendCancel()
	if err != nil {
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   realtime.DecisionDeny,
			Reason:     fmt.Sprintf("failed to dispatch approval_request over WS (fail-closed): %v", err),
		})
		return
	}

	waitDur := time.Until(expiresAt)
	if waitDur <= 0 {
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   realtime.DecisionDeny,
			Reason:     "remote approval timed out (fail-closed)",
		})
		return
	}
	timer := time.NewTimer(waitDur)
	defer timer.Stop()

	select {
	case out := <-ch:
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   out.decision,
			Reason:     out.reason,
		})
	case <-timer.C:
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   realtime.DecisionDeny,
			Reason:     "remote approval timed out before decision (fail-closed)",
		})
	case <-r.Context().Done():
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   realtime.DecisionDeny,
			Reason:     "hook ipc request cancelled (fail-closed)",
		})
	case <-b.closedCh:
		writeIPCJSON(w, IPCResponse{
			ApprovalID: approvalID,
			Decision:   realtime.DecisionDeny,
			Reason:     "daemon stopped during approval (fail-closed)",
		})
	}
}

func writeIPCJSON(w http.ResponseWriter, resp IPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}

func isLoopbackAddress(addr string) bool {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
