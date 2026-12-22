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
	maxLocalTerminalQueue     = 16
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

type terminalTask struct {
	requestID string
	content   string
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

	handoffMu sync.Mutex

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
	terminalQueue        []terminalTask
	handoffRunning       bool
	pendingHandoff       *PendingHandoff
	pendingHandoffPrefix string
	pendingHandoffEpoch  uint64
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
				w.ClearUncertainBlock()
				w.WakeClaim()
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
	depth := len(w.terminalQueue)
	if w.inFlight != nil {
		depth++
	}
	return w.binding, w.writerState, w.uncertainBlocked, depth
}

// SubmitTerminalInput 接收来自本机终端客户端（yia-link chat）的输入，加入与手机共享的统一串行队列。
func (w *Worker) SubmitTerminalInput(_ context.Context, rawContent string) (terminal.SendResponse, error) {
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
	if len(w.terminalQueue) >= maxLocalTerminalQueue {
		w.mu.Unlock()
		return terminal.SendResponse{}, terminal.ErrQueueFull
	}
	w.terminalQueue = append(w.terminalQueue, terminalTask{
		requestID: reqID,
		content:   content,
	})
	depth := len(w.terminalQueue)
	if w.inFlight != nil {
		depth++
	}
	w.mu.Unlock()

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishInputQueued("terminal", reqID, content, depth)
	}
	w.WakeClaim()
	return terminal.SendResponse{
		RequestID:  reqID,
		Status:     protocol.InputQueued,
		QueueDepth: depth,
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

// Run 持有 OS 级单写者锁并运行串行消费、心跳与执行循环，ctx 取消后优雅停机并释放锁。
func (w *Worker) Run(ctx context.Context) error {
	if w.cfg.LockManager != nil {
		handle, err := w.cfg.LockManager.Acquire(w.binding.ProjectID, w.binding.WorkspaceID)
		if err != nil {
			return err
		}
		w.mu.Lock()
		w.lockHandle = handle
		w.mu.Unlock()
		defer func() {
			w.mu.Lock()
			h := w.lockHandle
			w.lockHandle = nil
			w.mu.Unlock()
			if h != nil {
				_ = h.Release()
			}
		}()
	}

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.SetHandlers(w.SubmitTerminalInput, w.TerminalStatus)
		b, ws, unc := w.Snapshot()
		w.cfg.TerminalHub.UpdateStatus(b, ws, unc)
	}

	taskCh := make(chan claimedTask, 1)
	var wg sync.WaitGroup

	// 1. 串行执行协程：同一 LinkID 严格一次只消费一条任务（手机与终端统一串行）。
	execDone := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(execDone)
		for task := range taskCh {
			if task.isTerminal {
				w.executeTerminalTask(ctx, task)
			} else {
				w.executeClaimedTask(ctx, task)
			}
		}
	}()

	// 2. 心跳保活协程：锁外执行 HTTP IO。
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.sendHeartbeat(ctx)
		ticker := time.NewTicker(w.cfg.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.sendHeartbeat(ctx)
			}
		}
	}()

	// 3. 轮询 + WS 实时唤醒领取协程：收到 input_queued 立即领取，无 WS 时仍由 ticker 轮询保底。
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		defer close(taskCh)

		w.tryDispatchOnce(ctx, taskCh)
		ticker := time.NewTicker(w.cfg.PollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.wakeClaimCh:
				w.tryDispatchOnce(ctx, taskCh)
			case <-ticker.C:
				w.tryDispatchOnce(ctx, taskCh)
			}
		}
	}()

	// 4. 可选主动出站 WS 隧道协程：断连重连绝不重放未确认在途输入。
	if w.cfg.Realtime != nil {
		w.cfg.Realtime.SetHandlers(
			func(ev realtime.Event) { w.HandleRealtimeEvent(ctx, ev) },
			func(err error) { w.HandleRealtimeDisconnect(err) },
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.cfg.Realtime.Run(ctx)
		}()
	}

	<-ctx.Done()

	// 优雅停机：取消正在运行的执行器，等待 poller 关闭 taskCh 并排空执行协程。
	w.mu.Lock()
	cancel := w.execCancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if w.cfg.ApprovalBridge != nil {
		w.cfg.ApprovalBridge.FailAllPending("worker shutting down (fail-closed)")
	}

	<-pollDone
	wg.Wait()
	<-execDone

	// 仅在未处于 uncertain 阻塞态时上报 offline 心跳（避免覆盖 uncertain 告警态）。
	w.mu.Lock()
	blocked := w.uncertainBlocked
	b := w.binding
	w.mu.Unlock()
	if !blocked {
		offCtx, offCancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
		_, _ = w.cfg.Client.Heartbeat(offCtx, protocol.HeartbeatReq{
			LinkID:      b.LinkID,
			InstanceID:  b.InstanceID,
			SwitchEpoch: b.SwitchEpoch,
			WriterState: protocol.WriterOffline,
		})
		offCancel()
	}
	return nil
}

func (w *Worker) sendHeartbeat(ctx context.Context) {
	w.mu.Lock()
	b := w.binding
	ws := w.writerState
	wasUncertain := w.uncertainBlocked
	w.mu.Unlock()

	// 本地处于 uncertain 阻塞态时不主动上报 WriterState="uncertain"，
	// 防止网页端人工核对恢复 idle 后被本机心跳重新覆盖回 uncertain；
	// 若服务端仍有未核对记录，服务端 Heartbeat 会强制维持并返回 writer_state="uncertain"。
	reportState := ws
	if wasUncertain {
		reportState = ""
	}

	reqCtx, cancel := context.WithTimeout(ctx, w.cfg.ReportTimeout)
	defer cancel()
	link, err := w.cfg.Client.Heartbeat(reqCtx, protocol.HeartbeatReq{
		LinkID:      b.LinkID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: b.SwitchEpoch,
		WriterState: reportState,
	})
	if err != nil {
		if ctx.Err() == nil {
			w.cfg.Logf("heartbeat warning: %v", err)
		}
		return
	}
	if link != nil && link.WriterState == protocol.WriterUncertain {
		w.markUncertainBlocked()
		return
	}
	if wasUncertain && link != nil && link.WriterState != "" && link.WriterState != protocol.WriterUncertain {
		w.ClearUncertainBlock()
		w.WakeClaim()
	}
}

func (w *Worker) markUncertainBlocked() {
	w.mu.Lock()
	changed := !w.uncertainBlocked || w.writerState != protocol.WriterUncertain
	w.uncertainBlocked = true
	w.writerState = protocol.WriterUncertain
	b := w.binding
	ws := w.writerState
	unc := w.uncertainBlocked
	w.mu.Unlock()

	if changed && w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.UpdateStatus(b, ws, unc)
	}
}

func (w *Worker) tryDispatchOnce(ctx context.Context, taskCh chan<- claimedTask) {
	if w.tryPopTerminalTask(ctx, taskCh) {
		return
	}
	w.tryClaimOnce(ctx, taskCh)
}

func (w *Worker) tryPopTerminalTask(ctx context.Context, taskCh chan<- claimedTask) bool {
	w.mu.Lock()
	if w.stopping || w.uncertainBlocked || w.inFlight != nil || !w.binding.Enabled || len(w.terminalQueue) == 0 {
		w.mu.Unlock()
		return false
	}
	next := w.terminalQueue[0]
	w.terminalQueue = w.terminalQueue[1:]
	b := w.binding
	task := claimedTask{
		input: protocol.InputView{
			RequestID:       next.requestID,
			LinkID:          b.LinkID,
			SwitchEpoch:     b.SwitchEpoch,
			Source:          "terminal",
			Engine:          b.Engine,
			NativeSessionID: b.NativeSessionID,
			Content:         next.content,
			Status:          protocol.InputRunning,
		},
		epoch:      b.SwitchEpoch,
		isTerminal: true,
	}
	w.inFlight = &task
	w.inFlightDone = make(chan struct{})
	w.writerState = protocol.WriterRunning
	w.mu.Unlock()

	select {
	case taskCh <- task:
		return true
	case <-ctx.Done():
		w.finishInFlight(false)
		return true
	}
}

func (w *Worker) tryClaimOnce(ctx context.Context, taskCh chan<- claimedTask) {
	w.mu.Lock()
	if w.stopping || w.uncertainBlocked || w.inFlight != nil || !w.binding.Enabled {
		w.mu.Unlock()
		return
	}
	b := w.binding
	w.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, w.cfg.ReportTimeout)
	resp, err := w.cfg.Client.Claim(reqCtx, protocol.ClaimReq{
		LinkID:      b.LinkID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: b.SwitchEpoch,
	})
	cancel()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "uncertain") {
			w.markUncertainBlocked()
		}
		if ctx.Err() == nil {
			w.cfg.Logf("claim warning: %v", err)
		}
		return
	}
	if resp == nil || resp.Input == nil || resp.Lease == "" {
		return
	}

	task := claimedTask{
		input: *resp.Input,
		lease: resp.Lease,
		epoch: b.SwitchEpoch,
	}

	w.mu.Lock()
	if w.stopping || w.binding.SwitchEpoch != b.SwitchEpoch {
		w.mu.Unlock()
		w.reportFinal(task, protocol.InputCancelled, "", "", "worker entered handoff stop before execution started")
		return
	}
	w.inFlight = &task
	w.inFlightDone = make(chan struct{})
	w.writerState = protocol.WriterRunning
	w.mu.Unlock()

	select {
	case taskCh <- task:
	case <-ctx.Done():
		// 刚领取尚未执行即停机：显式上报 uncertain，严禁静默丢弃或自动重放。
		w.reportFinal(task, protocol.InputUncertain, "", "", "worker shutting down before execution confirmed")
		w.finishInFlight(true)
	}
}

func (w *Worker) executeClaimedTask(runCtx context.Context, task claimedTask) {
	// 第一步：上报 claimed -> running，确保服务端记录进入 running 态并刷新执行租约。
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()

	startCtx, startCancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
	_, startErr := w.cfg.Client.Report(startCtx, protocol.ReportReq{
		LinkID:      b.LinkID,
		RequestID:   task.input.RequestID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: task.epoch,
		Lease:       task.lease,
		Phase:       protocol.InputRunning,
		Message:     "execution started",
	})
	startCancel()
	if startErr != nil {
		// 无法确认服务端是否已受理开始上报，保守标为 uncertain 禁重放。
		w.reportFinal(task, protocol.InputUncertain, "", "", fmt.Sprintf("failed to report running start: %v", startErr))
		w.finishInFlight(true)
		return
	}
	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishTurnStarted("mobile", task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content)
	}

	// 第二步：启动 running -> running 定时续租协程，支撑长耗时任务。
	renewCtx, renewCancel := context.WithCancel(context.Background())
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		ticker := time.NewTicker(w.cfg.LeaseRenewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				rCtx, rCancel := context.WithTimeout(renewCtx, w.cfg.ReportTimeout)
				_, err := w.cfg.Client.Report(rCtx, protocol.ReportReq{
					LinkID:      b.LinkID,
					RequestID:   task.input.RequestID,
					InstanceID:  b.InstanceID,
					SwitchEpoch: task.epoch,
					Lease:       task.lease,
					Phase:       protocol.InputRunning,
					Message:     "lease renewed",
				})
				rCancel()
				if err != nil && renewCtx.Err() == nil {
					w.cfg.Logf("lease renew warning: %v", err)
				}
			}
		}
	}()

	// 第三步：派生独立超时上下文，受锁读取当前执行器与一次性接力前缀，锁外执行。
	execCtx, execCancel := context.WithTimeout(runCtx, w.cfg.ExecTimeout)
	content := task.input.Content
	w.mu.Lock()
	w.execCancel = execCancel
	exec := w.executor
	b = w.binding
	if w.pendingHandoffPrefix != "" {
		if b.Engine == protocol.EngineSol && task.epoch == w.pendingHandoffEpoch {
			content = w.pendingHandoffPrefix + "\n\n[USER INPUT]\n" + content
			w.pendingHandoffPrefix = ""
			w.pendingHandoffEpoch = 0
		} else if task.epoch > w.pendingHandoffEpoch {
			w.pendingHandoffPrefix = ""
			w.pendingHandoffEpoch = 0
		}
	}
	w.mu.Unlock()

	var (
		res     ExecResult
		execErr error
	)
	if exec == nil {
		execErr = errors.New("worker has nil engine executor")
	} else {
		res, execErr = exec.Execute(execCtx, ExecRequest{
			LinkID:          b.LinkID,
			RequestID:       task.input.RequestID,
			SwitchEpoch:     task.epoch,
			Sequence:        task.input.Sequence,
			Engine:          b.Engine,
			NativeSessionID: b.NativeSessionID,
			Content:         content,
			AttachmentIDs:   task.input.AttachmentIDs,
			OnDelta: func(delta string) {
				clean := realtime.SanitizeDelta(delta)
				if clean == "" {
					return
				}
				if w.cfg.TerminalHub != nil {
					w.cfg.TerminalHub.PublishDelta(task.input.RequestID, clean)
				}
				if w.cfg.Realtime == nil {
					return
				}
				w.cfg.Realtime.SendBestEffort(realtime.Event{
					Type:        realtime.EventStreamDelta,
					LinkID:      b.LinkID,
					SwitchEpoch: task.epoch,
					TS:          time.Now().UTC(),
					RequestID:   task.input.RequestID,
					Delta:       clean,
				})
			},
			OnToolEvent: func(toolName, toolSummary string) {
				cleanName := realtime.SanitizeToolName(toolName)
				cleanSummary := realtime.SanitizeToolSummary(toolSummary)
				if w.cfg.TerminalHub != nil {
					w.cfg.TerminalHub.PublishToolEvent(task.input.RequestID, cleanName, cleanSummary)
				}
				if w.cfg.Realtime == nil {
					return
				}
				w.cfg.Realtime.SendBestEffort(realtime.Event{
					Type:        realtime.EventToolEvent,
					LinkID:      b.LinkID,
					SwitchEpoch: task.epoch,
					TS:          time.Now().UTC(),
					RequestID:   task.input.RequestID,
					ToolName:    cleanName,
					ToolSummary: cleanSummary,
				})
			},
		})
	}

	execCancel()
	w.mu.Lock()
	w.execCancel = nil
	w.mu.Unlock()

	// 先完全停掉续租协程再上报终态，彻底杜绝续租与终态上报竞态。
	renewCancel()
	<-renewDone

	phase, turnID, answer, message, isUncertain := classifyOutcome(res, execErr)
	w.reportFinal(task, phase, turnID, answer, message)
	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishTurnFinished("mobile", task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content, phase, answer, message, isUncertain)
	}
	if isUncertain {
		w.mu.Lock()
		w.lastUncertainItem = fmt.Sprintf("%s: %s", task.input.RequestID, strings.TrimSpace(message))
		w.mu.Unlock()
	}
	w.finishInFlight(isUncertain)
}

func (w *Worker) executeTerminalTask(runCtx context.Context, task claimedTask) {
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()

	// 第一步：向服务端登记终端运行态（MirrorInput status=running），取得全局单调序号，保证手机/网页同步看到。
	startCtx, startCancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
	mirrored, startErr := w.cfg.Client.MirrorInput(startCtx, protocol.MirrorInputReq{
		LinkID:      b.LinkID,
		RequestID:   task.input.RequestID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: task.epoch,
		Content:     task.input.Content,
		Status:      protocol.InputRunning,
		Message:     "terminal execution started",
	})
	startCancel()
	if startErr != nil {
		errMsg := fmt.Sprintf("failed to mirror terminal turn start: %v", startErr)
		w.cfg.Logf("%s", errMsg)
		if w.cfg.TerminalHub != nil {
			w.cfg.TerminalHub.PublishTurnFinished("terminal", task.input.RequestID, 0, task.epoch, task.input.Content, protocol.InputFailed, "", errMsg, false)
		}
		w.finishInFlight(false)
		return
	}
	if mirrored != nil {
		task.input.Sequence = mirrored.Sequence
	}

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishTurnStarted("terminal", task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content)
	}
	if w.cfg.Realtime != nil {
		w.cfg.Realtime.SendBestEffort(realtime.Event{
			Type:        realtime.EventWriterState,
			LinkID:      b.LinkID,
			SwitchEpoch: task.epoch,
			TS:          time.Now().UTC(),
			WriterState: protocol.WriterRunning,
		})
	}

	// 第二步：长耗时任务定时续租（running -> running）。
	renewCtx, renewCancel := context.WithCancel(context.Background())
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		ticker := time.NewTicker(w.cfg.LeaseRenewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				rCtx, rCancel := context.WithTimeout(renewCtx, w.cfg.ReportTimeout)
				_, err := w.cfg.Client.MirrorInput(rCtx, protocol.MirrorInputReq{
					LinkID:      b.LinkID,
					RequestID:   task.input.RequestID,
					InstanceID:  b.InstanceID,
					SwitchEpoch: task.epoch,
					Content:     task.input.Content,
					Status:      protocol.InputRunning,
					Message:     "lease renewed",
				})
				rCancel()
				if err != nil && renewCtx.Err() == nil {
					w.cfg.Logf("terminal lease renew warning: %v", err)
				}
			}
		}
	}()

	// 第三步：使用与手机端完全相同的常驻 EngineExecutor 执行并双端同步流式输出。
	execCtx, execCancel := context.WithTimeout(runCtx, w.cfg.ExecTimeout)
	content := task.input.Content
	w.mu.Lock()
	w.execCancel = execCancel
	exec := w.executor
	b = w.binding
	if w.pendingHandoffPrefix != "" {
		if b.Engine == protocol.EngineSol && task.epoch == w.pendingHandoffEpoch {
			content = w.pendingHandoffPrefix + "\n\n[USER INPUT]\n" + content
			w.pendingHandoffPrefix = ""
			w.pendingHandoffEpoch = 0
		} else if task.epoch > w.pendingHandoffEpoch {
			w.pendingHandoffPrefix = ""
			w.pendingHandoffEpoch = 0
		}
	}
	w.mu.Unlock()

	var (
		res     ExecResult
		execErr error
	)
	if exec == nil {
		execErr = errors.New("worker has nil engine executor")
	} else {
		res, execErr = exec.Execute(execCtx, ExecRequest{
			LinkID:          b.LinkID,
			RequestID:       task.input.RequestID,
			SwitchEpoch:     task.epoch,
			Sequence:        task.input.Sequence,
			Engine:          b.Engine,
			NativeSessionID: b.NativeSessionID,
			Content:         content,
			OnDelta: func(delta string) {
				clean := realtime.SanitizeDelta(delta)
				if clean == "" {
					return
				}
				if w.cfg.TerminalHub != nil {
					w.cfg.TerminalHub.PublishDelta(task.input.RequestID, clean)
				}
				if w.cfg.Realtime == nil {
					return
				}
				w.cfg.Realtime.SendBestEffort(realtime.Event{
					Type:        realtime.EventStreamDelta,
					LinkID:      b.LinkID,
					SwitchEpoch: task.epoch,
					TS:          time.Now().UTC(),
					RequestID:   task.input.RequestID,
					Delta:       clean,
				})
			},
			OnToolEvent: func(toolName, toolSummary string) {
				cleanName := realtime.SanitizeToolName(toolName)
				cleanSummary := realtime.SanitizeToolSummary(toolSummary)
				if w.cfg.TerminalHub != nil {
					w.cfg.TerminalHub.PublishToolEvent(task.input.RequestID, cleanName, cleanSummary)
				}
				if w.cfg.Realtime == nil {
					return
				}
				w.cfg.Realtime.SendBestEffort(realtime.Event{
					Type:        realtime.EventToolEvent,
					LinkID:      b.LinkID,
					SwitchEpoch: task.epoch,
					TS:          time.Now().UTC(),
					RequestID:   task.input.RequestID,
					ToolName:    cleanName,
					ToolSummary: cleanSummary,
				})
			},
		})
	}

	execCancel()
	w.mu.Lock()
	w.execCancel = nil
	w.mu.Unlock()

	renewCancel()
	<-renewDone

	phase, turnID, answer, message, isUncertain := classifyOutcome(res, execErr)
	finalCtx, finalCancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
	_, finalErr := w.cfg.Client.MirrorInput(finalCtx, protocol.MirrorInputReq{
		LinkID:      b.LinkID,
		RequestID:   task.input.RequestID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: task.epoch,
		Content:     task.input.Content,
		Status:      phase,
		TurnID:      turnID,
		Answer:      answer,
		Message:     message,
	})
	finalCancel()
	if finalErr != nil {
		w.cfg.Logf("final terminal mirror (%s) failed: %v", phase, finalErr)
	}
	if w.cfg.Realtime != nil {
		ws := protocol.WriterIdle
		if isUncertain {
			ws = protocol.WriterUncertain
		}
		w.cfg.Realtime.SendBestEffort(realtime.Event{
			Type:        realtime.EventWriterState,
			LinkID:      b.LinkID,
			SwitchEpoch: task.epoch,
			TS:          time.Now().UTC(),
			WriterState: ws,
		})
	}
	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishTurnFinished("terminal", task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content, phase, answer, message, isUncertain)
	}
	if isUncertain {
		w.mu.Lock()
		w.lastUncertainItem = fmt.Sprintf("%s: %s", task.input.RequestID, strings.TrimSpace(message))
		w.mu.Unlock()
	}
	w.finishInFlight(isUncertain)
}

// classifyOutcome 执行“未知结果禁重放”不变量：
// 任何执行器错误、超时、中断或未明确状态一律归入 uncertain，绝不自动重试。
func classifyOutcome(res ExecResult, execErr error) (phase, turnID, answer, message string, isUncertain bool) {
	if execErr != nil {
		msg := res.Message
		if msg == "" {
			msg = fmt.Sprintf("executor interrupted or unknown outcome: %v", execErr)
		}
		return protocol.InputUncertain, res.TurnID, res.Answer, msg, true
	}
	switch res.Status {
	case protocol.InputCompleted, protocol.InputFailed, protocol.InputCancelled:
		return res.Status, res.TurnID, res.Answer, res.Message, false
	case protocol.InputUncertain, "":
		msg := res.Message
		if msg == "" {
			msg = "executor returned unknown outcome; manual review required before continuing"
		}
		return protocol.InputUncertain, res.TurnID, res.Answer, msg, true
	default:
		return protocol.InputUncertain, res.TurnID, res.Answer, fmt.Sprintf("unrecognized executor status %q", res.Status), true
	}
}

func (w *Worker) reportFinal(task claimedTask, phase, turnID, answer, message string) {
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
	defer cancel()

	_, err := w.cfg.Client.Report(ctx, protocol.ReportReq{
		LinkID:      b.LinkID,
		RequestID:   task.input.RequestID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: task.epoch,
		Lease:       task.lease,
		Phase:       phase,
		TurnID:      turnID,
		Answer:      answer,
		Message:     message,
	})
	if err != nil {
		w.cfg.Logf("final report (%s) failed: %v", phase, err)
	}
}

func (w *Worker) finishInFlight(isUncertain bool) {
	w.mu.Lock()
	doneCh := w.inFlightDone
	w.inFlight = nil
	w.inFlightDone = nil
	if isUncertain {
		w.uncertainBlocked = true
		w.writerState = protocol.WriterUncertain
	} else if w.stopping {
		w.writerState = protocol.WriterStopping
	} else if !w.uncertainBlocked {
		w.writerState = protocol.WriterIdle
	}
	b := w.binding
	ws := w.writerState
	unc := w.uncertainBlocked
	shouldWake := !isUncertain && !w.stopping && !w.uncertainBlocked
	w.mu.Unlock()

	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.UpdateStatus(b, ws, unc)
	}
	if doneCh != nil {
		close(doneCh)
	}
	if shouldWake {
		w.WakeClaim()
	}
}

// RetryPendingHandoff 在 Sol 恢复或所有者完成 uncertain review 后，复用冻结的 SessionLedger
// 恢复挂起交接，完成两段式 waiting_sol -> activated 热切换。
func (w *Worker) RetryPendingHandoff(ctx context.Context) (*protocol.AckStopResp, error) {
	ph := w.PendingHandoff()
	if ph == nil || !protocol.IsValidProjectLinkID(ph.HandoffID) {
		return nil, ErrNoPendingHandoff
	}
	return w.HandoffToSol(ctx, HandoffStopRequest{
		HandoffID:   ph.HandoffID,
		LedgerID:    ph.LedgerID,
		SolReady:    true,
		ToSessionID: ph.TargetSessionID,
	})
}

// HandoffToSol 执行停写交接门禁、Sol 探活与同进程热替换：
// 1. 先暂停领取并停止当前原执行器；
// 2. 强等旧 epoch 在途输入完全结清并完成 /report 上报，避免 20 分钟后异步 Expire 阻塞新 epoch；
// 3. 采集并上传冻结 SessionLedger（同 handoff_id 重试时复用已冻结的 LedgerID 与快照）；
// 4. 若配置了 SolProvisioner，探活并准备目标 Sol 会话：
//   - Sol 不可用：自动调用 ack-stop(sol_ready=false) 进入 waiting_sol（WriterState=offline，SwitchEpoch 不变）并保留 PendingHandoff；
//   - Sol 就绪：调用 ack-stop(sol_ready=true, to_session_id=<thread_id>)，成功后热替换 Worker 执行器并注入一次性 SessionLedger 接力摘要前缀；
// 5. 更新本地 state.json 与 IPC 描述文件，重连 WS（SwitchEpoch+1），并立即唤醒领取循环执行后续 Sol 输入。
func (w *Worker) HandoffToSol(ctx context.Context, req HandoffStopRequest) (*protocol.AckStopResp, error) {
	req.HandoffID = strings.TrimSpace(req.HandoffID)
	req.LedgerID = strings.TrimSpace(req.LedgerID)
	req.ToSessionID = strings.TrimSpace(req.ToSessionID)

	if !protocol.IsValidProjectLinkID(req.HandoffID) {
		return nil, fmt.Errorf("invalid handoff_id %q", req.HandoffID)
	}
	if req.ToSessionID != "" && !protocol.IsValidNativeSessionID(req.ToSessionID) {
		return nil, fmt.Errorf("invalid to_session_id %q", req.ToSessionID)
	}

	w.handoffMu.Lock()
	defer w.handoffMu.Unlock()

	// 第 1 步：进入 stopping、复用同 handoff_id 的已冻结上下文，并取消活跃执行。
	var frozenSnap *protocol.SessionLedgerView
	w.mu.Lock()
	if w.binding.Engine == protocol.EngineSol && w.binding.PendingHandoffID != req.HandoffID {
		w.mu.Unlock()
		return nil, errors.New("current engine is already sol")
	}
	if w.pendingHandoff != nil && w.pendingHandoff.HandoffID == req.HandoffID {
		if req.LedgerID == "" {
			req.LedgerID = w.pendingHandoff.LedgerID
		}
		if req.ToSessionID == "" {
			req.ToSessionID = w.pendingHandoff.TargetSessionID
		}
		frozenSnap = cloneLedgerView(w.pendingHandoff.FrozenLedger)
	}
	w.stopping = true
	if !w.uncertainBlocked && w.writerState != protocol.WriterOffline {
		w.writerState = protocol.WriterStopping
	}
	oldExec := w.executor
	cancel := w.execCancel
	doneCh := w.inFlightDone
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if oldExec != nil {
		if err := oldExec.Stop(ctx); err != nil {
			return nil, fmt.Errorf("stop engine executor before handoff: %w", err)
		}
	}

	// 第 2 步：强等待旧 epoch 在途任务结清并完成 /report 上报，绝不在在途未结清时直接调用 ack-stop。
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for in-flight input settlement before ack-stop: %w", ctx.Err())
		}
	}

	// 第 3 步：采集并上传冻结 SessionLedger（同 handoff_id 重试时复用已冻结的 LedgerID，避免服务端拒绝替换）。
	w.mu.Lock()
	b := w.binding
	uncertainItem := w.lastUncertainItem
	w.mu.Unlock()

	ledgerID := req.LedgerID
	if ledgerID == "" && w.cfg.Ledger != nil {
		var uncertainItems []string
		if uncertainItem != "" {
			if latest, err := w.cfg.Ledger.Latest(b.LinkID); err == nil && latest != nil {
				uncertainItems = append(uncertainItems, latest.UncertainItems...)
			}
			exists := false
			for _, it := range uncertainItems {
				if it == uncertainItem {
					exists = true
					break
				}
			}
			if !exists {
				uncertainItems = append(uncertainItems, uncertainItem)
			}
		}
		snap, err := w.cfg.Ledger.Capture(ctx, ledger.CaptureParams{
			LinkID:              b.LinkID,
			Engine:              b.Engine,
			NativeSessionID:     b.NativeSessionID,
			SwitchEpoch:         b.SwitchEpoch,
			WorkspaceRoot:       b.LocalRoot,
			LocalTranscriptPath: b.LocalTranscriptPath,
			UncertainItems:      uncertainItems,
		})
		if err == nil && snap != nil {
			frozenSnap = cloneLedgerView(snap)
			if uploaded, upErr := w.cfg.Client.UploadLedger(ctx, protocol.LedgerViewToReq(b.InstanceID, *snap)); upErr == nil && uploaded != nil {
				ledgerID = uploaded.LedgerID
				frozenSnap = cloneLedgerView(uploaded)
			}
		}
	}
	if frozenSnap == nil && w.cfg.Ledger != nil {
		if latest, err := w.cfg.Ledger.Latest(b.LinkID); err == nil && latest != nil {
			frozenSnap = cloneLedgerView(latest)
		}
	}

	// 第 4 步：若配置了 SolProvisioner，探活并准备目标 Sol 执行器与 thread_id。
	solReady := req.SolReady
	toSessionID := req.ToSessionID
	var (
		newSolExec   EngineExecutor
		provisionErr error
	)
	if w.cfg.SolProvisioner != nil {
		solExec, threadID, err := w.cfg.SolProvisioner(ctx, b, req.ToSessionID)
		if err == nil {
			threadID = strings.TrimSpace(threadID)
			switch {
			case solExec == nil:
				err = errors.New("sol provisioner returned nil executor")
			case !protocol.IsValidNativeSessionID(threadID):
				stopSolBestEffort(solExec)
				solExec = nil
				err = fmt.Errorf("sol provisioner returned invalid thread_id %q", threadID)
			case req.ToSessionID != "" && threadID != req.ToSessionID:
				stopSolBestEffort(solExec)
				solExec = nil
				err = fmt.Errorf("sol provisioner thread_id mismatch: want %q got %q", req.ToSessionID, threadID)
			}
		}
		if err != nil {
			provisionErr = err
			solReady = false
			toSessionID = ""
			w.cfg.Logf("sol provisioner unavailable for handoff %s: %v; acknowledging stop as waiting_sol", req.HandoffID, err)
		} else {
			newSolExec = solExec
			solReady = true
			toSessionID = threadID
		}
	}

	// 第 5 步：调用 /device/ai/link/handoff/ack-stop（支持 waiting_sol -> activated 两段式）。
	resp, err := w.cfg.Client.AckStopHandoff(ctx, protocol.AckStopReq{
		HandoffID:   req.HandoffID,
		InstanceID:  b.InstanceID,
		LedgerID:    ledgerID,
		SolReady:    solReady,
		ToSessionID: toSessionID,
	})
	if err != nil {
		// ack-stop 失败（如存在未核对 uncertain 返回 409）时立刻清理刚建连的 Sol 进程并保留冻结交接上下文待重试。
		stopSolBestEffort(newSolExec)
		w.mu.Lock()
		w.pendingHandoff = &PendingHandoff{
			HandoffID:       req.HandoffID,
			TargetSessionID: req.ToSessionID,
			LedgerID:        ledgerID,
			FrozenLedger:    cloneLedgerView(frozenSnap),
			FromEngine:      b.Engine,
			FromSessionID:   b.NativeSessionID,
			Stage:           b.PendingHandoffStage,
			LastError:       err.Error(),
			UpdatedAt:       time.Now().UTC(),
		}
		w.mu.Unlock()
		return nil, err
	}

	// 第 6 步：同步更新本地绑定状态、热替换执行器、注入一次性 SessionLedger 接力摘要前缀。
	var staleSolExec EngineExecutor
	w.mu.Lock()
	fromEngine := w.binding.Engine
	fromSessionID := w.binding.NativeSessionID

	w.binding.SwitchEpoch = resp.Link.SwitchEpoch
	w.binding.Engine = resp.Link.Engine
	w.binding.NativeSessionID = resp.Link.NativeSessionID
	w.binding.WriterState = resp.Link.WriterState
	w.binding.PendingHandoffID = resp.Handoff.HandoffID
	w.binding.PendingHandoffStage = resp.Handoff.Stage
	if resp.Handoff.LedgerID != "" {
		w.binding.LatestLedgerID = resp.Handoff.LedgerID
	} else if ledgerID != "" {
		w.binding.LatestLedgerID = ledgerID
	}
	if resp.Handoff.LedgerDigest != "" {
		w.binding.LatestLedgerDigest = resp.Handoff.LedgerDigest
	}
	if frozenSnap != nil && frozenSnap.LedgerSeq > w.binding.LastLedgerSeq {
		w.binding.LastLedgerSeq = frozenSnap.LedgerSeq
	}
	w.binding.UpdatedAt = time.Now().UTC()

	if resp.Handoff.Stage == protocol.HandoffActivated {
		if newSolExec != nil {
			w.executor = newSolExec
		}
		if resp.Link.Capabilities.Protocol != "" {
			w.binding.Capabilities = resp.Link.Capabilities
		} else {
			w.binding.Capabilities = protocol.DefaultCapabilitiesForEngine(protocol.EngineSol)
		}
		if frozenSnap != nil {
			w.pendingHandoffPrefix = FormatHandoffLedgerPrefix(*frozenSnap, fromEngine, fromSessionID)
			w.pendingHandoffEpoch = resp.Link.SwitchEpoch
		}
		w.pendingHandoff = nil
		w.lastUncertainItem = ""
		w.stopping = false
		w.uncertainBlocked = false
		w.writerState = protocol.WriterIdle
	} else if resp.Handoff.Stage == protocol.HandoffWaitingSol {
		staleSolExec = newSolExec
		w.stopping = true
		w.writerState = protocol.WriterOffline
		effectiveLedgerID := resp.Handoff.LedgerID
		if effectiveLedgerID == "" {
			effectiveLedgerID = ledgerID
		}
		lastErr := ""
		if provisionErr != nil {
			lastErr = provisionErr.Error()
		}
		w.pendingHandoff = &PendingHandoff{
			HandoffID:       resp.Handoff.HandoffID,
			TargetSessionID: req.ToSessionID,
			LedgerID:        effectiveLedgerID,
			FrozenLedger:    cloneLedgerView(frozenSnap),
			FromEngine:      fromEngine,
			FromSessionID:   fromSessionID,
			Stage:           protocol.HandoffWaitingSol,
			LastError:       lastErr,
			UpdatedAt:       time.Now().UTC(),
		}
	} else {
		staleSolExec = newSolExec
	}
	updatedBinding := w.binding
	w.mu.Unlock()

	stopSolBestEffort(staleSolExec)

	if w.cfg.Store != nil {
		_, _ = w.cfg.Store.Update(func(st *state.LocalState) error {
			st.Bindings[updatedBinding.LinkID] = updatedBinding
			return nil
		})
	}
	if w.cfg.ApprovalBridge != nil {
		_ = w.cfg.ApprovalBridge.UpdateBinding(updatedBinding)
	}
	if w.cfg.TerminalHub != nil {
		bSnap, wsSnap, uncSnap := w.Snapshot()
		w.cfg.TerminalHub.UpdateStatus(bSnap, wsSnap, uncSnap)
	}
	if resp.Handoff.Stage == protocol.HandoffActivated {
		if w.cfg.Realtime != nil {
			w.cfg.Realtime.TriggerReconnect()
		}
		w.WakeClaim()
	}
	return resp, nil
}

func stopSolBestEffort(exec EngineExecutor) {
	if exec == nil {
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = exec.Stop(stopCtx)
	cancel()
}
