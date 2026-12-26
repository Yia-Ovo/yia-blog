package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"yia-link/internal/approval"
	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
	"yia-link/internal/terminal"
)

const (
	defaultPollInterval       = 500 * time.Millisecond
	defaultHeartbeatInterval  = 15 * time.Second
	defaultLeaseRenewInterval = 5 * time.Minute
	defaultExecTimeout        = 15 * time.Minute
	defaultReportTimeout      = 5 * time.Second
	maxTerminalContentRunes   = 4000
)

// ExecRequest 传递给可插拔 EngineExecutor 的串行执行任务。
type ExecRequest struct {
	LinkID          string
	RequestID       string
	SwitchEpoch     uint64
	Sequence        uint64
	Engine          string
	NativeSessionID string
	Content         string
	AttachmentIDs   []string
	OnDelta         func(delta string)
	OnToolEvent     func(toolName, toolSummary string)
}

// ExecResult 为执行器返回的终态结果。
type ExecResult struct {
	Status  string // completed | failed | uncertain | cancelled
	TurnID  string
	Answer  string
	Message string
}

// EngineExecutor 为三引擎适配器预留的统一执行接口（M2 仅接假执行器，M3 接入真实 Sol/CC/Neon）。
type EngineExecutor interface {
	Execute(ctx context.Context, req ExecRequest) (ExecResult, error)
	Stop(ctx context.Context) error
}

// SolFactory 为可注入的 Sol 探活与会话准备器（SolProvisioner）：
// 若 targetSessionID 非空则按该 ID 执行 thread/resume 并校验一致；
// 若为空则由 SolAdapter 执行 thread/start 返回新 thread_id。
type SolFactory func(ctx context.Context, binding state.Binding, targetSessionID string) (EngineExecutor, string, error)

// ErrNoPendingHandoff 表示当前 Worker 没有待恢复的 waiting_sol 或未完成交接。
var ErrNoPendingHandoff = errors.New("no pending handoff to retry")

// PendingHandoff 保存等待 Sol 恢复（waiting_sol）或被门禁暂缓（如 409 uncertain）时的冻结交接上下文。
type PendingHandoff struct {
	HandoffID       string
	TargetSessionID string
	LedgerID        string
	FrozenLedger    *protocol.SessionLedgerView
	FromEngine      string
	FromSessionID   string
	Stage           string
	LastError       string
	UpdatedAt       time.Time
}

// Config 配置串行执行 Worker。
type Config struct {
	Binding            state.Binding
	Client             client.DeviceClient
	LockManager        *lock.Manager
	Store              *state.Store
	Ledger             *ledger.Manager
	Executor           EngineExecutor
	SolProvisioner     SolFactory
	Realtime           *realtime.Tunnel
	ApprovalBridge     *approval.Bridge
	TerminalHub        *terminal.Hub
	OnHandoffRequested func(ctx context.Context, handoffID, toSessionID string)
	// InputReference 在锁外刷新并读取可信本机资料；不得提交或重放用户任务。
	InputReference func(ctx context.Context, binding state.Binding) (text, digest string, err error)
	// MemoryCommand 只处理本轮显式保存口令；成功回执必须来自持久化结果。
	MemoryCommand func(ctx context.Context, binding state.Binding, input protocol.InputView) (ExecResult, bool, error)
	// StudyPrepare 在模型启动前固定这一轮的共享训练版本，失败时不得执行模型。
	StudyPrepare func(ctx context.Context, binding state.Binding, input protocol.InputView) (reference string, err error)
	// StudyTurn 只补传已完成问答，不得再次执行模型或工具。
	StudyTurn func(ctx context.Context, binding state.Binding, input protocol.InputView, answer string) error
	// StudyAbort 只清理明确失败且无回答的准备记录，未知结果必须保留。
	StudyAbort         func(ctx context.Context, binding state.Binding, input protocol.InputView) error
	PollInterval       time.Duration
	HeartbeatInterval  time.Duration
	LeaseRenewInterval time.Duration
	ExecTimeout        time.Duration
	ReportTimeout      time.Duration
	Logf               func(format string, args ...any)
}

type claimedTask struct {
	input      protocol.InputView
	lease      string
	epoch      uint64
	isTerminal bool
}

// HandoffStopRequest 描述停写交接与两段式 Sol 激活参数。
type HandoffStopRequest struct {
	HandoffID   string
	LedgerID    string
	SolReady    bool
	ToSessionID string
}

// Worker 基于 goroutine + channel + context.Context 实现单 LinkID 严格串行消费、
// 心跳、running -> running 租约续期、异常转 uncertain 禁重放、停写清在途任务与优雅停机。
type Worker struct {
	cfg Config

	handoffMu  sync.Mutex
	recoveryMu sync.Mutex

	mu                   sync.Mutex
	executor             EngineExecutor
	binding              state.Binding
	writerState          string
	stopping             bool
	uncertainBlocked     bool
	lastUncertainItem    string
	inFlight             *claimedTask
	inFlightDone         chan struct{}
	execCancel           context.CancelFunc
	lockHandle           *lock.Handle
	wakeClaimCh          chan struct{}
	handoffRunning       bool
	pendingHandoff       *PendingHandoff
	pendingHandoffPrefix string
	pendingHandoffEpoch  uint64
	referenceText        string
	referenceDigest      string
	referenceSentDigest  string
	referenceSentEpoch   uint64
}

// New 创建 Worker 实例。
func New(cfg Config) (*Worker, error) {
	if cfg.Client == nil {
		return nil, errors.New("worker requires device client")
	}
	if cfg.Executor == nil {
		return nil, errors.New("worker requires engine executor")
	}
	if !protocol.IsValidProjectLinkID(cfg.Binding.LinkID) || !protocol.IsValidProjectLinkID(cfg.Binding.InstanceID) {
		return nil, errors.New("worker requires valid binding link_id and instance_id")
	}
	if cfg.Binding.SwitchEpoch == 0 {
		cfg.Binding.SwitchEpoch = 1
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = defaultHeartbeatInterval
	}
	if cfg.LeaseRenewInterval <= 0 {
		cfg.LeaseRenewInterval = defaultLeaseRenewInterval
	}
	if cfg.ExecTimeout <= 0 {
		cfg.ExecTimeout = defaultExecTimeout
	}
	if cfg.ReportTimeout <= 0 {
		cfg.ReportTimeout = defaultReportTimeout
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}

	ws := cfg.Binding.WriterState
	if ws == "" {
		ws = protocol.WriterIdle
	}
	w := &Worker{
		cfg:         cfg,
		executor:    cfg.Executor,
		binding:     cfg.Binding,
		writerState: ws,
		wakeClaimCh: make(chan struct{}, 1),
	}
	if cfg.Binding.RecoveryRequestID != "" || cfg.Binding.PendingFinalReport != nil {
		w.uncertainBlocked = true
		w.writerState = protocol.WriterUncertain
	}
	if cfg.Binding.PendingHandoffStage == protocol.HandoffWaitingSol && protocol.IsValidProjectLinkID(cfg.Binding.PendingHandoffID) {
		w.stopping = true
		w.writerState = protocol.WriterOffline
		w.pendingHandoff = &PendingHandoff{
			HandoffID:     cfg.Binding.PendingHandoffID,
			LedgerID:      cfg.Binding.LatestLedgerID,
			FromEngine:    cfg.Binding.Engine,
			FromSessionID: cfg.Binding.NativeSessionID,
			Stage:         protocol.HandoffWaitingSol,
			UpdatedAt:     cfg.Binding.UpdatedAt,
		}
	}
	return w, nil
}

// SetExecutor 并发安全地热替换当前 Worker 持有的 EngineExecutor（锁外执行，不中断在途任务）。
func (w *Worker) SetExecutor(exec EngineExecutor) {
	if exec == nil {
		return
	}
	w.mu.Lock()
	w.executor = exec
	w.mu.Unlock()
}

// Executor 返回当前生效的 EngineExecutor（并发安全）。
func (w *Worker) Executor() EngineExecutor {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.executor
}

// StopExecutor 并发安全地读取当前 EngineExecutor 并在锁外调用 Stop。
func (w *Worker) StopExecutor(ctx context.Context) error {
	exec := w.Executor()
	if exec == nil {
		return nil
	}
	return exec.Stop(ctx)
}

// PendingHandoff 返回当前待恢复的交接状态副本（无待恢复交接时返回 nil）。
func (w *Worker) PendingHandoff() *PendingHandoff {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pendingHandoff == nil {
		return nil
	}
	cp := *w.pendingHandoff
	cp.FrozenLedger = cloneLedgerView(w.pendingHandoff.FrozenLedger)
	return &cp
}

// CurrentRequestID 返回当前在途已领取输入的 request_id（空闲时返回空字符串，供远程审批桥绑定）。
func (w *Worker) CurrentRequestID() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.inFlight == nil {
		return ""
	}
	return w.inFlight.input.RequestID
}

// WakeClaim 立即唤醒领取协程尝试领取新任务（非阻塞，由 WS input_queued 事件触发）。
func (w *Worker) WakeClaim() {
	select {
	case w.wakeClaimCh <- struct{}{}:
	default:
	}
}

// HandleRealtimeEvent 处理服务端经出站 WS 推送的实时下行事件：
// - input_queued: 立即触发领取（无 WS 时由定时器轮询保底）；
// - handoff_requested: 携带 handoff_id 时触发受控停写交接；
// - approval_decision: 路由到本地 IPC 审批桥唤醒挂起的 PreToolUse Hook。
func (w *Worker) HandleRealtimeEvent(ctx context.Context, ev realtime.Event) {
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()

	if ev.LinkID != b.LinkID {
		return
	}

	switch ev.Type {
	case realtime.EventInputQueued:
		if ev.SwitchEpoch == 0 || ev.SwitchEpoch == b.SwitchEpoch {
			w.WakeClaim()
		}

	case realtime.EventWriterState:
		if ev.WriterState == protocol.WriterIdle && (ev.SwitchEpoch == 0 || ev.SwitchEpoch == b.SwitchEpoch) {
			w.mu.Lock()
			blocked := w.uncertainBlocked
			w.mu.Unlock()
			if blocked {
				w.reconcileRecovery(ctx)
			}
		}

	case realtime.EventHandoffRequested:
		if !protocol.IsValidProjectLinkID(ev.HandoffID) {
			return
		}
		if b.Engine != protocol.EngineCC && b.Engine != protocol.EngineNeon {
			return
		}
		w.mu.Lock()
		if w.handoffRunning {
			w.mu.Unlock()
			return
		}
		w.handoffRunning = true
		w.mu.Unlock()

		go func(handoffID, toSessionID string) {
			defer func() {
				w.mu.Lock()
				w.handoffRunning = false
				w.mu.Unlock()
			}()
			if w.cfg.OnHandoffRequested != nil {
				w.cfg.OnHandoffRequested(ctx, handoffID, toSessionID)
				return
			}
			hCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if _, err := w.HandoffToSol(hCtx, HandoffStopRequest{
				HandoffID:   handoffID,
				SolReady:    toSessionID != "",
				ToSessionID: toSessionID,
			}); err != nil {
				w.cfg.Logf("realtime handoff_requested (%s) failed: %v", handoffID, err)
			}
		}(ev.HandoffID, ev.ToSessionID)

	case realtime.EventApprovalDecision:
		if w.cfg.ApprovalBridge != nil {
			w.cfg.ApprovalBridge.Resolve(ev)
		}
	}
}

// HandleRealtimeDisconnect 在出站 WS 断连时立即将所有挂起的远程审批 fail-closed 返回 deny。
func (w *Worker) HandleRealtimeDisconnect(err error) {
	if w.cfg.ApprovalBridge != nil {
		w.cfg.ApprovalBridge.FailAllPending("realtime websocket disconnected (fail-closed)")
	}
}

// Snapshot 返回当前 Worker 的绑定与写者状态副本（线程安全）。
func (w *Worker) Snapshot() (state.Binding, string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.binding, w.writerState, w.uncertainBlocked
}

// TerminalStatus 返回本机终端总线所需的绑定状态、写者状态、阻塞态与本地排队深度。
func (w *Worker) TerminalStatus() (state.Binding, string, bool, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	depth := 0
	if w.inFlight != nil {
		depth++
	}
	return w.binding, w.writerState, w.uncertainBlocked, depth
}

// SubmitTerminalInput 接收来自本机终端客户端（yia-link chat）的输入，加入与手机共享的统一串行队列。
func (w *Worker) SubmitTerminalInput(ctx context.Context, rawContent string) (terminal.SendResponse, error) {
	content := strings.TrimSpace(rawContent)
	if content == "" || !utf8.ValidString(content) || utf8.RuneCountInString(content) > maxTerminalContentRunes {
		return terminal.SendResponse{}, fmt.Errorf("%w: content must be 1..%d valid UTF-8 runes", terminal.ErrInvalidInput, maxTerminalContentRunes)
	}
	var rb [12]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return terminal.SendResponse{}, fmt.Errorf("generate terminal request_id: %w", err)
	}
	reqID := "req_term_" + hex.EncodeToString(rb[:])

	w.mu.Lock()
	if !w.binding.Enabled {
		w.mu.Unlock()
		return terminal.SendResponse{}, errors.New("project link is disabled")
	}
	if w.stopping {
		w.mu.Unlock()
		return terminal.SendResponse{}, errors.New("worker is stopping or handing off to Sol")
	}
	if w.uncertainBlocked {
		w.mu.Unlock()
		return terminal.SendResponse{}, errors.New("execution blocked by unreviewed uncertain turn; review on web first")
	}
	b := w.binding
	w.mu.Unlock()
	// Both sources receive their sequence at server acceptance, then use the same Claim path.
	requestCtx, cancel := context.WithTimeout(ctx, w.cfg.ReportTimeout)
	defer cancel()
	input, err := w.cfg.Client.MirrorInput(requestCtx, protocol.MirrorInputReq{
		LinkID: b.LinkID, RequestID: reqID, InstanceID: b.InstanceID, SwitchEpoch: b.SwitchEpoch,
		Content: content, Status: protocol.InputQueued,
	})
	if err != nil {
		return terminal.SendResponse{}, err
	}
	if input == nil || input.RequestID != reqID || input.SwitchEpoch != b.SwitchEpoch {
		return terminal.SendResponse{}, errors.New("terminal queue receipt could not be verified")
	}

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishInputQueued("terminal", reqID, content, 0)
	}
	w.WakeClaim()
	return terminal.SendResponse{
		RequestID:  reqID,
		Status:     protocol.InputQueued,
		QueueDepth: 0,
	}, nil
}

// ClearUncertainBlock 在所有者已在服务端完成 review 后解除本地阻塞标记，允许继续领取新输入（绝不重放旧输入）。
func (w *Worker) ClearUncertainBlock() {
	w.mu.Lock()
	w.uncertainBlocked = false
	w.lastUncertainItem = ""
	if !w.stopping && w.writerState == protocol.WriterUncertain {
		w.writerState = protocol.WriterIdle
	}
	b := w.binding
	ws := w.writerState
	unc := w.uncertainBlocked
	w.mu.Unlock()

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.UpdateStatus(b, ws, unc)
	}
}
