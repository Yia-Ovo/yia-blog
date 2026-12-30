package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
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

// 供 worker / hub 共享的明确错误哨兵，便于 HTTP 状态码映射。
var (
	ErrInvalidInput = errors.New("invalid terminal input")
	ErrQueueFull    = errors.New("terminal input queue is full")
)
