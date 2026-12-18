package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	deviceWSPath          = "/api/blog/v1/device/ai/link/ws"
	defaultInitialBackoff = 200 * time.Millisecond
	defaultMaxBackoff     = 15 * time.Second
	defaultPingInterval   = 20 * time.Second
	defaultSendQueueSize  = 64
)

// ErrNotConnected 表示当前出站 WS 隧道未建立（绝不缓存跨重连重放）。
var ErrNotConnected = errors.New("realtime websocket tunnel is not connected")

// TunnelConfig 配置电脑端主动出站 RFC 6455 WS 隧道客户端。
type TunnelConfig struct {
	BaseURL         string
	Token           string
	BindingProvider func() BindingInfo
	OnEvent         func(Event)
	OnConnect       func()
	OnDisconnect    func(error)
	InitialBackoff  time.Duration
	MaxBackoff      time.Duration
	PingInterval    time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	DialTimeout     time.Duration
	SendQueueSize   int
	Logf            func(format string, args ...any)
}

// Tunnel 维护单一主动出站 WebSocket 隧道与指数退避断线重连。
// 核心不变量：断连重连绝不自动重放未确认的在途输入或旧连接缓冲事件。
type Tunnel struct {
	cfg TunnelConfig

	mu           sync.Mutex
	activeConn   *Conn
	activeSend   chan []byte
	reconnectCh  chan struct{}
	onEvent      func(Event)
	onDisconnect func(error)
}

// NewTunnel 创建出站 WS 隧道客户端。
func NewTunnel(cfg TunnelConfig) (*Tunnel, error) {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		return nil, errors.New("realtime tunnel requires server base url")
	}
	if cfg.BindingProvider == nil {
		return nil, errors.New("realtime tunnel requires BindingProvider")
	}
	if cfg.InitialBackoff <= 0 {
		cfg.InitialBackoff = defaultInitialBackoff
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = defaultMaxBackoff
	}
	if cfg.MaxBackoff < cfg.InitialBackoff {
		cfg.MaxBackoff = cfg.InitialBackoff
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = defaultPingInterval
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = wsDefaultReadTO
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = wsDefaultWriteTO
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = wsDefaultDialTO
	}
	if cfg.SendQueueSize <= 0 {
		cfg.SendQueueSize = defaultSendQueueSize
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Tunnel{
		cfg:          cfg,
		reconnectCh:  make(chan struct{}, 1),
		onEvent:      cfg.OnEvent,
		onDisconnect: cfg.OnDisconnect,
	}, nil
}

// SetHandlers 允许 Worker 在创建后安全挂载下行事件与断连回调（线程安全）。
func (t *Tunnel) SetHandlers(onEvent func(Event), onDisconnect func(error)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if onEvent != nil {
		prev := t.onEvent
		if prev != nil {
			t.onEvent = func(ev Event) {
				prev(ev)
				onEvent(ev)
			}
		} else {
			t.onEvent = onEvent
		}
	}
	if onDisconnect != nil {
		prev := t.onDisconnect
		if prev != nil {
			t.onDisconnect = func(err error) {
				prev(err)
				onDisconnect(err)
			}
		} else {
			t.onDisconnect = onDisconnect
		}
	}
}

// BuildWSURL 构造严格符合 M3A 冻结合同的设备端 WS URL。
func BuildWSURL(baseURL string, b BindingInfo) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil {
		return "", fmt.Errorf("parse base url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		u.Scheme = "ws"
	case "https", "wss":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported base url scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("base url missing host")
	}
	u.Path = strings.TrimRight(u.Path, "/") + deviceWSPath
	q := u.Query()
	q.Set("link_id", b.LinkID)
	q.Set("instance_id", b.InstanceID)
	q.Set("switch_epoch", strconv.FormatUint(b.SwitchEpoch, 10))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// IsConnected 返回当前是否持有活跃 WS 连接。
func (t *Tunnel) IsConnected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activeConn != nil
}

// TriggerReconnect 主动触发重连（如 SwitchEpoch 推进后按新版本重新建连），绝不重放旧事件。
func (t *Tunnel) TriggerReconnect() {
	select {
	case t.reconnectCh <- struct{}{}:
	default:
	}
	t.mu.Lock()
	conn := t.activeConn
	t.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// SendBestEffort 非阻塞推送实时流事件（如 stream_delta / tool_event）。
// 队列满或断连时立即丢弃返回 false，绝不阻塞主执行器，也绝不跨重连重放。
func (t *Tunnel) SendBestEffort(ev Event) bool {
	payload, err := json.Marshal(ev)
	if err != nil {
		return false
	}
	t.mu.Lock()
	ch := t.activeSend
	t.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- payload:
		return true
	default:
		return false
	}
}

// SendImmediate 在当前活跃 WS 连接上立即同步发送一帧（用于 approval_request 等时敏事件）。
// 若当前断连立即报错返回，绝不缓存到下次重连后重放。
func (t *Tunnel) SendImmediate(ctx context.Context, ev Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal realtime event: %w", err)
	}
	t.mu.Lock()
	conn := t.activeConn
	t.mu.Unlock()
	if conn == nil {
		return ErrNotConnected
	}
	timeout := t.cfg.WriteTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem > 0 && rem < timeout {
			timeout = rem
		}
	}
	return conn.WriteText(payload, timeout)
}

// Run 阻塞运行主动出站 WS 隧道及指数退避重连循环，直到 ctx 取消。
func (t *Tunnel) Run(ctx context.Context) {
	backoff := t.cfg.InitialBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		connectedAt, immediateReconnect, err := t.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		// 若连接曾成功建立且维持了一定时间，重置退避时间。
		if !connectedAt.IsZero() && time.Since(connectedAt) >= t.cfg.InitialBackoff {
			backoff = t.cfg.InitialBackoff
		}
		if err != nil {
			t.cfg.Logf("ws tunnel disconnected: %v", err)
		}
		if immediateReconnect {
			backoff = t.cfg.InitialBackoff
			continue
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-t.reconnectCh:
			timer.Stop()
			backoff = t.cfg.InitialBackoff
		case <-timer.C:
		}
		backoff *= 2
		if backoff > t.cfg.MaxBackoff {
			backoff = t.cfg.MaxBackoff
		}
	}
}

func (t *Tunnel) runOnce(ctx context.Context) (time.Time, bool, error) {
	b := t.cfg.BindingProvider()
	wsURL, err := BuildWSURL(t.cfg.BaseURL, b)
	if err != nil {
		return time.Time{}, false, err
	}
	headers := make(http.Header)
	if strings.TrimSpace(t.cfg.Token) != "" {
		headers.Set("Authorization", "Bearer "+strings.TrimSpace(t.cfg.Token))
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, t.cfg.DialTimeout)
	conn, err := Dial(dialCtx, wsURL, headers)
	dialCancel()
	if err != nil {
		return time.Time{}, false, err
	}

	connectedAt := time.Now()
	// 每次新建连接分配全新有界 sendCh；断连时立即清空丢弃，严格杜绝跨重连重放。
	sendCh := make(chan []byte, t.cfg.SendQueueSize)

	t.mu.Lock()
	t.activeConn = conn
	t.activeSend = sendCh
	t.mu.Unlock()

	defer func() {
		t.mu.Lock()
		if t.activeConn == conn {
			t.activeConn = nil
			t.activeSend = nil
		}
		t.mu.Unlock()
		_ = conn.Close()
		// 丢弃未发出的旧连接流式事件，绝不跨重连重放。
		for {
			select {
			case <-sendCh:
			default:
				return
			}
		}
	}()

	if t.cfg.OnConnect != nil {
		t.cfg.OnConnect()
	}

	readErrCh := make(chan error, 1)
	go func() {
		readErrCh <- t.readLoop(conn)
	}()

	pingTicker := time.NewTicker(t.cfg.PingInterval)
	defer pingTicker.Stop()

	var disconnectErr error
	immediateReconnect := false

loop:
	for {
		select {
		case <-ctx.Done():
			_ = conn.WriteClose(1000, "shutdown", t.cfg.WriteTimeout)
			_ = conn.Close()
			disconnectErr = ctx.Err()
			break loop
		case <-t.reconnectCh:
			_ = conn.WriteClose(1000, "epoch-switch", t.cfg.WriteTimeout)
			_ = conn.Close()
			immediateReconnect = true
			break loop
		case err := <-readErrCh:
			disconnectErr = err
			break loop
		case payload := <-sendCh:
			if err := conn.WriteText(payload, t.cfg.WriteTimeout); err != nil {
				_ = conn.Close()
				disconnectErr = err
				break loop
			}
		case <-pingTicker.C:
			if err := conn.WritePing(nil, t.cfg.WriteTimeout); err != nil {
				_ = conn.Close()
				disconnectErr = err
				break loop
			}
		}
	}

	t.mu.Lock()
	onDisc := t.onDisconnect
	t.mu.Unlock()
	if onDisc != nil {
		onDisc(disconnectErr)
	}
	return connectedAt, immediateReconnect, disconnectErr
}

func (t *Tunnel) readLoop(conn *Conn) error {
	for {
		op, payload, err := conn.ReadFrame(t.cfg.ReadTimeout)
		if err != nil {
			return err
		}
		switch op {
		case OpcodePing:
			if err := conn.WritePong(payload, t.cfg.WriteTimeout); err != nil {
				return err
			}
		case OpcodePong:
			// 传输层 Pong，仅保活。
		case OpcodeClose:
			_ = conn.WriteFrame(OpcodeClose, payload, t.cfg.WriteTimeout)
			return ErrCloseReceived
		case OpcodeText:
			var ev Event
			if err := json.Unmarshal(payload, &ev); err != nil {
				t.cfg.Logf("ignore malformed ws event: %v", err)
				continue
			}
			t.mu.Lock()
			handler := t.onEvent
			t.mu.Unlock()
			if handler != nil {
				handler(ev)
			}
		}
	}
}
