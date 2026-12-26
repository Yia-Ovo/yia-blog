package terminal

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
	"yia-link/internal/state"
)

const (
	descriptorVersion    = 1
	headerSecret         = "X-Yia-Link-Secret"
	pathStatus           = "/v1/terminal/status"
	pathEvents           = "/v1/terminal/events"
	pathSend             = "/v1/terminal/send"
	maxSendBodyBytes     = 64 << 10
	maxRecentTurns       = 30
	maxLiveAnswerBytes   = 256 << 10
	subscriberBufferSize = 256
)

// EventType 定义本机共享终端总线推送的实时事件类型。
type EventType string

const (
	EventSnapshot      EventType = "snapshot"
	EventInputQueued   EventType = "input_queued"
	EventTurnStarted   EventType = "turn_started"
	EventStreamDelta   EventType = "stream_delta"
	EventToolEvent     EventType = "tool_event"
	EventTurnFinished  EventType = "turn_finished"
	EventStatusChanged EventType = "status_changed"
)

// Descriptor 原子写入 <stateDir>/ipc/<linkID>.term.json（0600），供本机终端客户端安全发现并鉴权连接。
type Descriptor struct {
	Version         int       `json:"version"`
	LinkID          string    `json:"link_id"`
	ProjectID       string    `json:"project_id"`
	WorkspaceLabel  string    `json:"workspace_label"`
	Engine          string    `json:"engine"`
	NativeSessionID string    `json:"native_session_id"`
	SwitchEpoch     uint64    `json:"switch_epoch"`
	Address         string    `json:"address"`
	Secret          string    `json:"secret"`
	PID             int       `json:"pid"`
	CreatedAt       time.Time `json:"created_at"`
}

// TurnRecord 保存最近完成的对话轮次摘要，供新接入的终端窗口即时回显上下文。
type TurnRecord struct {
	Source      string    `json:"source"` // mobile | terminal
	RequestID   string    `json:"request_id"`
	Sequence    uint64    `json:"sequence"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	Content     string    `json:"content"`
	Status      string    `json:"status"`
	Answer      string    `json:"answer,omitempty"`
	Message     string    `json:"message,omitempty"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
}

// ActiveTurn 描述当前正在执行中的在途轮次与已流式输出片段。
type ActiveTurn struct {
	Source      string    `json:"source"`
	RequestID   string    `json:"request_id"`
	Sequence    uint64    `json:"sequence"`
	SwitchEpoch uint64    `json:"switch_epoch"`
	Content     string    `json:"content"`
	LiveAnswer  string    `json:"live_answer,omitempty"`
	StartedAt   time.Time `json:"started_at"`
}

// StatusSnapshot 为终端连接与 /status 查询返回的完整共享状态。
type StatusSnapshot struct {
	LinkID           string       `json:"link_id"`
	ProjectID        string       `json:"project_id"`
	WorkspaceLabel   string       `json:"workspace_label"`
	Engine           string       `json:"engine"`
	NativeSessionID  string       `json:"native_session_id"`
	SwitchEpoch      uint64       `json:"switch_epoch"`
	WriterState      string       `json:"writer_state"`
	UncertainBlocked bool         `json:"uncertain_blocked"`
	QueueDepth       int          `json:"queue_depth"`
	RecentTurns      []TurnRecord `json:"recent_turns,omitempty"`
	ActiveTurn       *ActiveTurn  `json:"active_turn,omitempty"`
}

// Event 是 daemon 通过本机 loopback SSE 广播给全部终端客户端的统一事件。
type Event struct {
	Type             EventType       `json:"type"`
	TS               time.Time       `json:"ts"`
	Source           string          `json:"source,omitempty"`
	RequestID        string          `json:"request_id,omitempty"`
	Sequence         uint64          `json:"sequence,omitempty"`
	SwitchEpoch      uint64          `json:"switch_epoch,omitempty"`
	Content          string          `json:"content,omitempty"`
	Delta            string          `json:"delta,omitempty"`
	ToolName         string          `json:"tool_name,omitempty"`
	ToolSummary      string          `json:"tool_summary,omitempty"`
	Status           string          `json:"status,omitempty"`
	Answer           string          `json:"answer,omitempty"`
	Message          string          `json:"message,omitempty"`
	WriterState      string          `json:"writer_state,omitempty"`
	UncertainBlocked bool            `json:"uncertain_blocked,omitempty"`
	Engine           string          `json:"engine,omitempty"`
	NativeSessionID  string          `json:"native_session_id,omitempty"`
	QueueDepth       int             `json:"queue_depth,omitempty"`
	Snapshot         *StatusSnapshot `json:"snapshot,omitempty"`
}

// SendRequest 为终端客户端向本机共享后台提交一条输入的请求体。
type SendRequest struct {
	Content string `json:"content"`
}

// SendResponse 为终端输入进入统一串行队列后的回执。
type SendResponse struct {
	RequestID  string `json:"request_id"`
	Status     string `json:"status"`
	QueueDepth int    `json:"queue_depth"`
}

// SubmitFunc 由 worker.Worker 注入，将终端输入放入与手机共享的统一串行队列。
type SubmitFunc func(ctx context.Context, content string) (SendResponse, error)

// StatusFunc 由 worker.Worker 注入，返回实时绑定状态、写者状态、阻塞态与排队深度。
type StatusFunc func() (binding state.Binding, writerState string, uncertainBlocked bool, queueDepth int)

// HubConfig 配置 daemon 侧本机共享终端回环总线。
type HubConfig struct {
	StateDir string
	Binding  state.Binding
	Submit   SubmitFunc
	Status   StatusFunc
	Now      func() time.Time
}

// Hub 在 127.0.0.1:0 提供带 256-bit 随机密钥鉴权的本机终端总线：
// 多个终端窗口（VS Code / PowerShell / Git Bash / Windows Terminal）可同时附着，
// 共享同一常驻引擎与串行队列，关闭任意终端窗口不影响后台 daemon 或其他终端/手机。
type Hub struct {
	cfg    HubConfig
	secret string

	mu          sync.Mutex
	binding     state.Binding
	writerState string
	uncertain   bool
	listener    net.Listener
	server      *http.Server
	descPath    string
	closed      bool
	subscribers map[chan Event]struct{}
	recent      []TurnRecord
	active      *ActiveTurn
}

// DescriptorPath 返回指定 linkID 对应的本机终端总线描述文件路径。
func DescriptorPath(stateDir, linkID string) (string, error) {
	if strings.TrimSpace(stateDir) == "" {
		return "", errors.New("state dir is required")
	}
	if !protocol.IsValidProjectLinkID(linkID) {
		return "", fmt.Errorf("invalid link_id %q", linkID)
	}
	return filepath.Join(stateDir, "ipc", linkID+".term.json"), nil
}

// LoadDescriptor 从私有状态目录读取并校验本机终端总线描述文件（仅允许 loopback 地址）。
func LoadDescriptor(stateDir, linkID string) (*Descriptor, error) {
	path, err := DescriptorPath(stateDir, linkID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var desc Descriptor
	if err := json.Unmarshal(raw, &desc); err != nil {
		return nil, fmt.Errorf("decode terminal descriptor: %w", err)
	}
	if desc.Version != descriptorVersion || desc.LinkID != linkID || strings.TrimSpace(desc.Secret) == "" {
		return nil, errors.New("invalid terminal descriptor metadata")
	}
	if !isLoopbackAddress(desc.Address) {
		return nil, fmt.Errorf("terminal descriptor address %q is not loopback", desc.Address)
	}
	return &desc, nil
}

// DiscoverDescriptor 根据可选 linkID 或本地 state.json 中最新启用的活跃绑定定位共享后台。
func DiscoverDescriptor(stateDir, linkID string) (*Descriptor, error) {
	linkID = strings.TrimSpace(linkID)
	if linkID == "" {
		store, err := state.NewStore(stateDir)
		if err != nil {
			return nil, err
		}
		stateDir = store.Dir()
		st, err := store.Load()
		if err != nil {
			return nil, err
		}
		var best state.Binding
		found := false
		for _, b := range st.Bindings {
			if !b.Enabled {
				continue
			}
			if !found || b.UpdatedAt.After(best.UpdatedAt) {
				best = b
				found = true
			}
		}
		if !found {
			return nil, errors.New("no enabled project-link binding found in local state")
		}
		linkID = best.LinkID
	} else if strings.TrimSpace(stateDir) == "" {
		store, err := state.NewStore("")
		if err != nil {
			return nil, err
		}
		stateDir = store.Dir()
	}
	return LoadDescriptor(stateDir, linkID)
}

// NewHub 创建本机共享终端回环总线。
func NewHub(cfg HubConfig) (*Hub, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("terminal hub requires state dir")
	}
	if !protocol.IsValidProjectLinkID(cfg.Binding.LinkID) {
		return nil, errors.New("terminal hub requires valid link_id")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	var secretBytes [32]byte
	if _, err := rand.Read(secretBytes[:]); err != nil {
		return nil, fmt.Errorf("generate terminal hub secret: %w", err)
	}
	ws := cfg.Binding.WriterState
	if ws == "" {
		ws = protocol.WriterIdle
	}
	return &Hub{
		cfg:         cfg,
		secret:      hex.EncodeToString(secretBytes[:]),
		binding:     cfg.Binding,
		writerState: ws,
		subscribers: make(map[chan Event]struct{}),
	}, nil
}

// SetHandlers 允许在 Worker 创建完成后绑定 Submit 与 Status 回调。
func (h *Hub) SetHandlers(submit SubmitFunc, status StatusFunc) {
	h.mu.Lock()
	h.cfg.Submit = submit
	h.cfg.Status = status
	h.mu.Unlock()
}

// Start 在 127.0.0.1:0 监听并原子写入 0600 终端描述文件。
func (h *Hub) Start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("terminal hub already closed")
	}
	if h.listener != nil {
		return nil
	}
	descPath, err := DescriptorPath(h.cfg.StateDir, h.binding.LinkID)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen terminal loopback hub: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc(pathStatus, h.handleStatus)
	mux.HandleFunc(pathEvents, h.handleEvents)
	mux.HandleFunc(pathSend, h.handleSend)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	h.listener = ln
	h.server = srv
	h.descPath = descPath

	if err := h.writeDescriptorLocked(); err != nil {
		_ = ln.Close()
		h.listener = nil
		h.server = nil
		return err
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return nil
}

// Address 返回实际监听地址（127.0.0.1:<port>）。
func (h *Hub) Address() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.listener == nil {
		return ""
	}
	return h.listener.Addr().String()
}

// Close 停止监听、断开所有本机终端订阅并移除描述文件。
func (h *Hub) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	srv := h.server
	ln := h.listener
	descPath := h.descPath
	subs := h.subscribers
	h.subscribers = make(map[chan Event]struct{})
	h.mu.Unlock()

	for ch := range subs {
		close(ch)
	}
	var err error
	if srv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = srv.Shutdown(shutCtx)
		cancel()
	} else if ln != nil {
		err = ln.Close()
	}
	if descPath != "" {
		_ = os.Remove(descPath)
	}
	return err
}

// UpdateStatus 刷新绑定、写者状态与阻塞态，更新描述文件并广播 status_changed。
func (h *Hub) UpdateStatus(binding state.Binding, writerState string, uncertainBlocked bool) {
	h.mu.Lock()
	changed := h.binding.Engine != binding.Engine ||
		h.binding.SwitchEpoch != binding.SwitchEpoch ||
		h.binding.NativeSessionID != binding.NativeSessionID ||
		h.binding.WorkspaceLabel != binding.WorkspaceLabel
	h.binding = binding
	if writerState != "" {
		h.writerState = writerState
	}
	h.uncertain = uncertainBlocked
	if changed && h.listener != nil && !h.closed {
		_ = h.writeDescriptorLocked()
	}
	ev := Event{
		Type:             EventStatusChanged,
		TS:               h.cfg.Now().UTC(),
		SwitchEpoch:      binding.SwitchEpoch,
		WriterState:      h.writerState,
		UncertainBlocked: uncertainBlocked,
		Engine:           binding.Engine,
		NativeSessionID:  binding.NativeSessionID,
	}
	h.broadcastLocked(ev)
	h.mu.Unlock()
}

// PublishInputQueued 通知已连接终端有新输入进入统一串行队列。
func (h *Hub) PublishInputQueued(source, requestID, content string, queueDepth int) {
	h.mu.Lock()
	h.broadcastLocked(Event{
		Type:       EventInputQueued,
		TS:         h.cfg.Now().UTC(),
		Source:     source,
		RequestID:  requestID,
		Content:    content,
		QueueDepth: queueDepth,
	})
	h.mu.Unlock()
}

// PublishTurnStarted 标记某轮次（手机或终端）开始在唯一引擎上执行。
func (h *Hub) PublishTurnStarted(source, requestID string, sequence, epoch uint64, content string) {
	now := h.cfg.Now().UTC()
	h.mu.Lock()
	h.writerState = protocol.WriterRunning
	h.active = &ActiveTurn{
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		StartedAt:   now,
	}
	h.broadcastLocked(Event{
		Type:        EventTurnStarted,
		TS:          now,
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		WriterState: protocol.WriterRunning,
	})
	h.mu.Unlock()
}

// PublishDelta 广播流式文本增量给所有已附着终端并追加到在途快照缓冲。
func (h *Hub) PublishDelta(requestID, delta string) {
	if delta == "" {
		return
	}
	h.mu.Lock()
	if h.active != nil && h.active.RequestID == requestID {
		if len(h.active.LiveAnswer)+len(delta) <= maxLiveAnswerBytes {
			h.active.LiveAnswer += delta
		}
	}
	h.broadcastLocked(Event{
		Type:      EventStreamDelta,
		TS:        h.cfg.Now().UTC(),
		RequestID: requestID,
		Delta:     delta,
	})
	h.mu.Unlock()
}

// PublishToolEvent 广播工具执行状态给所有已附着终端。
func (h *Hub) PublishToolEvent(requestID, toolName, toolSummary string) {
	if strings.TrimSpace(toolName) == "" {
		return
	}
	h.mu.Lock()
	h.broadcastLocked(Event{
		Type:        EventToolEvent,
		TS:          h.cfg.Now().UTC(),
		RequestID:   requestID,
		ToolName:    toolName,
		ToolSummary: toolSummary,
	})
	h.mu.Unlock()
}

// PublishTurnFinished 记录已结束轮次并广播终态给所有已附着终端。
func (h *Hub) PublishTurnFinished(source, requestID string, sequence, epoch uint64, content, status, answer, message string, isUncertain bool) {
	now := h.cfg.Now().UTC()
	h.mu.Lock()
	startedAt := now
	if h.active != nil && h.active.RequestID == requestID {
		startedAt = h.active.StartedAt
		if answer == "" && h.active.LiveAnswer != "" {
			answer = h.active.LiveAnswer
		}
		h.active = nil
	}
	rec := TurnRecord{
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		Status:      status,
		Answer:      answer,
		Message:     message,
		StartedAt:   startedAt,
		FinishedAt:  now,
	}
	h.recent = append(h.recent, rec)
	if len(h.recent) > maxRecentTurns {
		h.recent = h.recent[len(h.recent)-maxRecentTurns:]
	}
	if isUncertain {
		h.uncertain = true
		h.writerState = protocol.WriterUncertain
	} else if !h.uncertain {
		h.writerState = protocol.WriterIdle
	}
	h.broadcastLocked(Event{
		Type:             EventTurnFinished,
		TS:               now,
		Source:           source,
		RequestID:        requestID,
		Sequence:         sequence,
		SwitchEpoch:      epoch,
		Content:          content,
		Status:           status,
		Answer:           answer,
		Message:          message,
		WriterState:      h.writerState,
		UncertainBlocked: h.uncertain,
	})
	h.mu.Unlock()
}

func (h *Hub) snapshot() StatusSnapshot {
	h.mu.Lock()
	statusFn := h.cfg.Status
	snap := h.snapshotLocked()
	h.mu.Unlock()
	if statusFn != nil {
		liveB, liveWS, liveUnc, liveDepth := statusFn()
		if liveB.LinkID != "" {
			snap.LinkID, snap.ProjectID, snap.WorkspaceLabel = liveB.LinkID, liveB.ProjectID, liveB.WorkspaceLabel
			snap.Engine, snap.NativeSessionID, snap.SwitchEpoch = liveB.Engine, liveB.NativeSessionID, liveB.SwitchEpoch
		}
		if liveWS != "" {
			snap.WriterState = liveWS
		}
		snap.UncertainBlocked, snap.QueueDepth = liveUnc, liveDepth
	}
	return snap
}

// snapshotLocked shares the same event boundary as subscriber registration.
func (h *Hub) snapshotLocked() StatusSnapshot {
	b := h.binding
	ws := h.writerState
	unc := h.uncertain
	recent := make([]TurnRecord, len(h.recent))
	copy(recent, h.recent)
	var active *ActiveTurn
	if h.active != nil {
		cp := *h.active
		active = &cp
	}
	return StatusSnapshot{
		LinkID:           b.LinkID,
		ProjectID:        b.ProjectID,
		WorkspaceLabel:   b.WorkspaceLabel,
		Engine:           b.Engine,
		NativeSessionID:  b.NativeSessionID,
		SwitchEpoch:      b.SwitchEpoch,
		WriterState:      ws,
		UncertainBlocked: unc,
		RecentTurns:      recent,
		ActiveTurn:       active,
	}
}

func (h *Hub) writeDescriptorLocked() error {
	desc := Descriptor{
		Version:         descriptorVersion,
		LinkID:          h.binding.LinkID,
		ProjectID:       h.binding.ProjectID,
		WorkspaceLabel:  h.binding.WorkspaceLabel,
		Engine:          h.binding.Engine,
		NativeSessionID: h.binding.NativeSessionID,
		SwitchEpoch:     h.binding.SwitchEpoch,
		Address:         h.listener.Addr().String(),
		Secret:          h.secret,
		PID:             os.Getpid(),
		CreatedAt:       h.cfg.Now().UTC(),
	}
	return state.AtomicWriteJSON(h.descPath, desc)
}

func (h *Hub) checkAuth(w http.ResponseWriter, r *http.Request) bool {
	got := r.Header.Get(headerSecret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(h.secret)) != 1 {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	return true
}

func (h *Hub) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

func (h *Hub) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxSendBodyBytes+1))
	if err != nil || len(raw) > maxSendBodyBytes {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var req SendRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	h.mu.Lock()
	submit := h.cfg.Submit
	h.mu.Unlock()
	if submit == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "worker submit handler not ready")
		return
	}
	resp, err := submit(r.Context(), req.Content)
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, ErrInvalidInput) {
			code = http.StatusBadRequest
		} else if errors.Is(err, ErrQueueFull) {
			code = http.StatusTooManyRequests
		}
		writeJSONError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Hub) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	ch := make(chan Event, subscriberBufferSize)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		writeJSONError(w, http.StatusServiceUnavailable, "terminal hub closed")
		return
	}
	h.subscribers[ch] = struct{}{}
	snap := h.snapshotLocked()
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if _, exists := h.subscribers[ch]; exists {
			delete(h.subscribers, ch)
		}
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	if err := writeSSEFrame(w, Event{
		Type:     EventSnapshot,
		TS:       h.cfg.Now().UTC(),
		Snapshot: &snap,
	}); err != nil {
		return
	}
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := writeSSEFrame(w, ev); err != nil {
				return
			}
			flusher.Flush()
		case <-keepalive.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEFrame(w io.Writer, ev Event) error {
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(raw))
	return err
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func isLoopbackAddress(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// 供 worker / hub 共享的明确错误哨兵，便于 HTTP 状态码映射。
var (
	ErrInvalidInput = errors.New("invalid terminal input")
	ErrQueueFull    = errors.New("terminal input queue is full")
)
