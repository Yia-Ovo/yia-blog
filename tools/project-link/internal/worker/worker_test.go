package worker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"yia-link/internal/approval"
	"yia-link/internal/client"
	"yia-link/internal/hook"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

// fakeM1Server 模拟 M1 blog-server /api/blog/v1/device/ai/link/* 关键状态机与合同约束。
type fakeM1Server struct {
	mu           sync.Mutex
	link         protocol.LinkView
	inputs       []protocol.InputView
	leases       map[string]string
	handoffs     map[string]*protocol.HandoffView
	ledgers      map[string]protocol.SessionLedgerView
	reportEvents []protocol.ReportReq
	ackStopOrder []string // 记录 report 与 ack-stop 的先后顺序，验证停写前结清在途任务。
	heartbeats   int
	uncertainID  string
}

func newFakeM1Server(linkID, instanceID, projectID, wsID string) *fakeM1Server {
	return &fakeM1Server{
		link: protocol.LinkView{
			LinkID:          linkID,
			ProjectID:       projectID,
			WorkspaceID:     wsID,
			WorkspaceLabel:  "yia-blog (main)",
			Engine:          protocol.EngineCC,
			NativeSessionID: "sess_fake_0001",
			InstanceID:      instanceID,
			Enabled:         true,
			SwitchEpoch:     1,
			WriterState:     protocol.WriterIdle,
		},
		leases:   make(map[string]string),
		handoffs: make(map[string]*protocol.HandoffView),
		ledgers:  make(map[string]protocol.SessionLedgerView),
	}
}

func (f *fakeM1Server) enqueue(reqID, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seq := uint64(len(f.inputs) + 1)
	f.inputs = append(f.inputs, protocol.InputView{
		RequestID:       reqID,
		LinkID:          f.link.LinkID,
		SwitchEpoch:     f.link.SwitchEpoch,
		Sequence:        seq,
		Source:          protocol.SourceMobile,
		Engine:          f.link.Engine,
		NativeSessionID: f.link.NativeSessionID,
		Content:         content,
		Status:          protocol.InputQueued,
	})
}

func (f *fakeM1Server) requestHandoff(handoffID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handoffs[handoffID] = &protocol.HandoffView{
		HandoffID:     handoffID,
		LinkID:        f.link.LinkID,
		FromEpoch:     f.link.SwitchEpoch,
		ToEpoch:       f.link.SwitchEpoch + 1,
		FromEngine:    f.link.Engine,
		FromSessionID: f.link.NativeSessionID,
		ToEngine:      protocol.EngineSol,
		Stage:         protocol.HandoffAwaitingStopAck,
	}
}

func (f *fakeM1Server) reviewUncertain(reqID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	for i := range f.inputs {
		if f.inputs[i].RequestID == reqID {
			f.inputs[i].ReviewedAt = &now
		}
	}
	if f.uncertainID == reqID {
		f.uncertainID = ""
		f.link.WriterState = protocol.WriterIdle
	}
}

func (f *fakeM1Server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnv := func(code int, msg string, data any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{
				Code:   code,
				Msg:    msg,
				ErrMsg: "",
				Data:   data,
			})
		}

		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.URL.Path {
		case "/api/blog/v1/device/ai/link/input/status":
			var req protocol.InputStatusReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			for _, input := range f.inputs {
				if input.LinkID == req.LinkID && input.RequestID == req.RequestID && input.SwitchEpoch == req.SwitchEpoch {
					writeEnv(protocol.CodeOK, "OK", input)
					return
				}
			}
			writeEnv(400, "input not found", nil)
		case "/api/blog/v1/device/ai/link/heartbeat":
			var req protocol.HeartbeatReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.heartbeats++
			if req.WriterState != "" {
				f.link.WriterState = req.WriterState
			}
			writeEnv(protocol.CodeOK, "OK", f.link)

		case "/api/blog/v1/device/ai/link/claim":
			var req protocol.ClaimReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			if f.uncertainID != "" {
				writeEnv(409, "unreviewed uncertain input blocks claim", nil)
				return
			}
			for i := range f.inputs {
				in := &f.inputs[i]
				if in.SwitchEpoch == f.link.SwitchEpoch && (in.Status == protocol.InputClaimed || in.Status == protocol.InputRunning) {
					writeEnv(protocol.CodeOK, "OK", protocol.ClaimResp{})
					return
				}
			}
			for i := range f.inputs {
				in := &f.inputs[i]
				if in.SwitchEpoch == f.link.SwitchEpoch && in.Status == protocol.InputQueued {
					in.Status = protocol.InputClaimed
					lease := "lease_" + in.RequestID
					f.leases[in.RequestID] = lease
					copied := *in
					writeEnv(protocol.CodeOK, "OK", protocol.ClaimResp{
						Input:      &copied,
						Lease:      lease,
						LeaseUntil: time.Now().UTC().Add(2 * time.Minute),
					})
					return
				}
			}
			writeEnv(protocol.CodeOK, "OK", protocol.ClaimResp{})

		case "/api/blog/v1/device/ai/link/report":
			var req protocol.ReportReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.reportEvents = append(f.reportEvents, req)
			f.ackStopOrder = append(f.ackStopOrder, "report:"+req.Phase)

			for i := range f.inputs {
				in := &f.inputs[i]
				if in.RequestID != req.RequestID {
					continue
				}
				if f.leases[req.RequestID] != req.Lease {
					writeEnv(403, "invalid lease", nil)
					return
				}
				in.Status = req.Phase
				in.TurnID = req.TurnID
				in.Answer = req.Answer
				in.Message = req.Message
				switch req.Phase {
				case protocol.InputRunning:
					f.link.WriterState = protocol.WriterRunning
				case protocol.InputUncertain:
					delete(f.leases, req.RequestID)
					f.uncertainID = req.RequestID
					f.link.WriterState = protocol.WriterUncertain
				case protocol.InputCompleted, protocol.InputFailed, protocol.InputCancelled:
					delete(f.leases, req.RequestID)
					f.link.WriterState = protocol.WriterIdle
				}
				writeEnv(protocol.CodeOK, "OK", protocol.ReportResp{Input: *in})
				return
			}
			writeEnv(400, "input not found", nil)

		case "/api/blog/v1/device/ai/link/ledger":
			var req protocol.LedgerReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			view := protocol.SessionLedgerView{
				LedgerID:         req.LedgerID,
				LinkID:           req.LinkID,
				Engine:           req.Engine,
				NativeSessionID:  req.NativeSessionID,
				SwitchEpoch:      req.SwitchEpoch,
				LedgerSeq:        req.LedgerSeq,
				CapturedAt:       req.CapturedAt,
				GitHead:          req.GitHead,
				GitBranch:        req.GitBranch,
				GitStatusSummary: req.GitStatusSummary,
				GitDiffStat:      req.GitDiffStat,
				VerifiedCommands: req.VerifiedCommands,
				UserDecisions:    req.UserDecisions,
				UnfinishedItems:  req.UnfinishedItems,
				UncertainItems:   req.UncertainItems,
				TranscriptAnchor: req.TranscriptAnchor,
				ContentSHA256:    req.ContentSHA256,
			}
			f.ledgers[req.LedgerID] = view
			f.link.LastLedgerSeq = req.LedgerSeq
			writeEnv(protocol.CodeOK, "OK", view)

		case "/api/blog/v1/device/ai/link/handoff/ack-stop":
			var req protocol.AckStopReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.ackStopOrder = append(f.ackStopOrder, "ack-stop")

			h, ok := f.handoffs[req.HandoffID]
			if !ok {
				writeEnv(400, "handoff not found", nil)
				return
			}
			if req.LedgerID != "" {
				if l, ok := f.ledgers[req.LedgerID]; ok {
					h.LedgerID = l.LedgerID
					h.LedgerDigest = l.ContentSHA256
				}
			}
			now := time.Now().UTC()
			if h.StopConfirmedAt == nil {
				h.StopConfirmedAt = &now
				h.StopConfirmedByInstanceID = req.InstanceID
			}
			if !req.SolReady {
				h.Stage = protocol.HandoffWaitingSol
				f.link.WriterState = protocol.WriterOffline
				writeEnv(protocol.CodeOK, "OK", protocol.AckStopResp{Handoff: *h, Link: f.link})
				return
			}
			if f.uncertainID != "" {
				writeEnv(409, "unreviewed uncertain input blocks activation", nil)
				return
			}
			h.Stage = protocol.HandoffActivated
			h.ToSessionID = req.ToSessionID
			f.link.SwitchEpoch = h.ToEpoch
			f.link.Engine = protocol.EngineSol
			f.link.NativeSessionID = req.ToSessionID
			f.link.WriterState = protocol.WriterIdle
			writeEnv(protocol.CodeOK, "OK", protocol.AckStopResp{Handoff: *h, Link: f.link})

		default:
			writeEnv(404, "not found", nil)
		}
	})
}

type fakeExecutor struct {
	mu      sync.Mutex
	fn      func(ctx context.Context, req ExecRequest) (ExecResult, error)
	calls   []ExecRequest
	stopped bool
}

func (e *fakeExecutor) Execute(ctx context.Context, req ExecRequest) (ExecResult, error) {
	e.mu.Lock()
	e.calls = append(e.calls, req)
	fn := e.fn
	e.mu.Unlock()
	return fn(ctx, req)
}

func (e *fakeExecutor) Stop(context.Context) error {
	e.mu.Lock()
	e.stopped = true
	e.mu.Unlock()
	return nil
}

func (e *fakeExecutor) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.calls)
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// TestWorkerClaimRenewCompleteAndGracefulShutdownReleasesLock 覆盖：
// 领取 -> running -> running 租约续期 -> completed -> 优雅停机释放 OS 单写者锁。
func TestWorkerClaimRenewCompleteAndGracefulShutdownReleasesLock(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	wsID := workspace.ComputeWorkspaceID(wsDir)
	const (
		linkID     = "lnk_worker_e2e_00001"
		instanceID = "inst_worker_e2e_0001"
	)

	fakeSrv := newFakeM1Server(linkID, instanceID, "yia-blog", wsID)
	fakeSrv.enqueue("req_worker_00000001", "run checks")
	ts := httptest.NewServer(fakeSrv.handler())
	defer ts.Close()

	devClient, err := client.NewHTTPClient(ts.URL, "test-token", ts.Client())
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	lockMgr, err := lock.NewManager(stateDir)
	if err != nil {
		t.Fatalf("lock.NewManager: %v", err)
	}
	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("state.NewStore: %v", err)
	}

	exec := &fakeExecutor{
		fn: func(ctx context.Context, req ExecRequest) (ExecResult, error) {
			// 保持运行足够长时间以触发至少一次 running -> running 续租上报。
			select {
			case <-time.After(110 * time.Millisecond):
				return ExecResult{
					Status:  protocol.InputCompleted,
					TurnID:  "turn_001",
					Answer:  "all checks passed",
					Message: "done",
				}, nil
			case <-ctx.Done():
				return ExecResult{}, ctx.Err()
			}
		},
	}

	w, err := New(Config{
		Binding: state.Binding{
			LinkID:          linkID,
			ProjectID:       "yia-blog",
			WorkspaceID:     wsID,
			LocalRoot:       wsDir,
			Engine:          protocol.EngineCC,
			NativeSessionID: "sess_fake_0001",
			InstanceID:      instanceID,
			Enabled:         true,
			SwitchEpoch:     1,
			WriterState:     protocol.WriterIdle,
		},
		Client:             devClient,
		LockManager:        lockMgr,
		Store:              store,
		Executor:           exec,
		PollInterval:       15 * time.Millisecond,
		HeartbeatInterval:  40 * time.Millisecond,
		LeaseRenewInterval: 35 * time.Millisecond,
		ExecTimeout:        2 * time.Second,
	})
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()

	waitUntil(t, 3*time.Second, func() bool {
		fakeSrv.mu.Lock()
		defer fakeSrv.mu.Unlock()
		return len(fakeSrv.inputs) == 1 && fakeSrv.inputs[0].Status == protocol.InputCompleted
	})

	// Worker 运行期间单写者 OS 锁必须被互斥占用。
	if _, err := lockMgr.Acquire("yia-blog", wsID); !errors.Is(err, lock.ErrLockHeld) {
		t.Fatalf("expected OS lock held while worker running, got %v", err)
	}

	fakeSrv.mu.Lock()
	runningReports := 0
	completedReports := 0
	for _, ev := range fakeSrv.reportEvents {
		switch ev.Phase {
		case protocol.InputRunning:
			runningReports++
		case protocol.InputCompleted:
			completedReports++
		}
	}
	hbCount := fakeSrv.heartbeats
	fakeSrv.mu.Unlock()

	// 至少 1 次启动 running + 1 次续租 running -> running。
	if runningReports < 2 {
		t.Fatalf("expected >= 2 running reports (start + lease renewal), got %d", runningReports)
	}
	if completedReports != 1 {
		t.Fatalf("expected 1 completed report, got %d", completedReports)
	}
	if hbCount < 1 {
		t.Fatalf("expected >= 1 heartbeat, got %d", hbCount)
	}

	// 优雅停机并验证单写者锁被释放。
	cancel()
	if err := <-runDone; err != nil {
		t.Fatalf("worker Run returned error on shutdown: %v", err)
	}
	h, err := lockMgr.Acquire("yia-blog", wsID)
	if err != nil {
		t.Fatalf("OS lock not released after graceful shutdown: %v", err)
	}
	_ = h.Release()
}

// TestWorkerInterruptTransitionsToUncertainAndForbidsReplay 覆盖：
// 执行器异常中断 -> 上报 uncertain -> 严禁自动重放旧输入且阻塞后续任务领取。
func TestWorkerInterruptTransitionsToUncertainAndForbidsReplay(t *testing.T) {
	wsDir := t.TempDir()
	wsID := workspace.ComputeWorkspaceID(wsDir)
	const (
		linkID     = "lnk_worker_unc_00001"
		instanceID = "inst_worker_unc_0001"
	)

	fakeSrv := newFakeM1Server(linkID, instanceID, "yia-blog", wsID)
	fakeSrv.enqueue("req_uncertain_00001", "dangerous write op")
	fakeSrv.enqueue("req_blocked_0000002", "next task must wait")
	ts := httptest.NewServer(fakeSrv.handler())
	defer ts.Close()

	devClient, _ := client.NewHTTPClient(ts.URL, "test-token", ts.Client())
	exec := &fakeExecutor{
		fn: func(ctx context.Context, req ExecRequest) (ExecResult, error) {
			return ExecResult{}, errors.New("connection dropped mid-turn")
		},
	}

	w, err := New(Config{
		Binding: state.Binding{
			LinkID:          linkID,
			ProjectID:       "yia-blog",
			WorkspaceID:     wsID,
			LocalRoot:       wsDir,
			Engine:          protocol.EngineNeon,
			NativeSessionID: "conv_unc_0001",
			InstanceID:      instanceID,
			Enabled:         true,
			SwitchEpoch:     1,
		},
		Client:            devClient,
		Executor:          exec,
		PollInterval:      15 * time.Millisecond,
		HeartbeatInterval: 100 * time.Millisecond,
		ExecTimeout:       time.Second,
	})
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()

	waitUntil(t, 2*time.Second, func() bool {
		fakeSrv.mu.Lock()
		defer fakeSrv.mu.Unlock()
		return fakeSrv.inputs[0].Status == protocol.InputUncertain
	})

	// 等待多轮轮询，确认既不会重放 req_uncertain_00001，也不会越过它执行 req_blocked_0000002。
	time.Sleep(100 * time.Millisecond)
	if calls := exec.callCount(); calls != 1 {
		t.Fatalf("uncertain task MUST NEVER be replayed and must block next task, got %d executor calls", calls)
	}
	_, writerState, blocked := w.Snapshot()
	if !blocked || writerState != protocol.WriterUncertain {
		t.Fatalf("expected worker uncertain blocked, got state=%q blocked=%v", writerState, blocked)
	}

	// 网页端人工核对后，下一次心跳必须观测到服务端恢复 idle，自动解除本机阻塞并继续领取后续新输入（且不重放旧 uncertain）。
	exec.fn = func(ctx context.Context, req ExecRequest) (ExecResult, error) {
		return ExecResult{Status: protocol.InputCompleted, TurnID: "turn_after_review", Answer: "ok:" + req.Content}, nil
	}
	fakeSrv.reviewUncertain("req_uncertain_00001")

	// 服务端完成回执先于本机收尾，必须同时等待两侧完成，避免把正常短暂running误报为失败。
	waitUntil(t, 2*time.Second, func() bool {
		fakeSrv.mu.Lock()
		completed := fakeSrv.inputs[1].Status == protocol.InputCompleted
		fakeSrv.mu.Unlock()
		_, localState, localBlocked := w.Snapshot()
		return completed && localState == protocol.WriterIdle && !localBlocked
	})
	if calls := exec.callCount(); calls != 2 {
		t.Fatalf("expected exactly 2 calls (1 uncertain + 1 subsequent after review, never replaying uncertain), got %d", calls)
	}
	_, writerState, blocked = w.Snapshot()
	if blocked || writerState != protocol.WriterIdle {
		t.Fatalf("expected worker unblocked and idle after web review, got state=%q blocked=%v", writerState, blocked)
	}

	cancel()
	<-runDone
}

// TestWorkerHandoffSettlesInFlightBeforeAckStopAndTwoStageActivation 覆盖：
// 1. 停写交接前必须先结清旧 epoch 在途任务并完成 /report，之后才允许调用 /handoff/ack-stop；
// 2. 两段式 Sol 激活：sol_ready=false -> waiting_sol -> review uncertain -> sol_ready=true -> activated (epoch+1)。
func TestWorkerHandoffSettlesInFlightBeforeAckStopAndTwoStageActivation(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	wsID := workspace.ComputeWorkspaceID(wsDir)
	const (
		linkID     = "lnk_worker_hoff_0001"
		instanceID = "inst_worker_hoff_001"
		handoffID  = "hoff_worker_e2e_0001"
	)

	fakeSrv := newFakeM1Server(linkID, instanceID, "yia-blog", wsID)
	fakeSrv.enqueue("req_inflight_000001", "long running turn")
	fakeSrv.requestHandoff(handoffID)
	ts := httptest.NewServer(fakeSrv.handler())
	defer ts.Close()

	devClient, _ := client.NewHTTPClient(ts.URL, "test-token", ts.Client())
	store, _ := state.NewStore(stateDir)
	ledgerMgr, _ := ledger.NewManager(stateDir, nil)

	started := make(chan struct{})
	exec := &fakeExecutor{
		fn: func(ctx context.Context, req ExecRequest) (ExecResult, error) {
			close(started)
			<-ctx.Done()
			// 模拟停写中断时无法确认原引擎是否已写盘，返回中断错误促使 Worker 上报 uncertain。
			return ExecResult{}, ctx.Err()
		},
	}

	w, err := New(Config{
		Binding: state.Binding{
			LinkID:          linkID,
			ProjectID:       "yia-blog",
			WorkspaceID:     wsID,
			LocalRoot:       wsDir,
			Engine:          protocol.EngineCC,
			NativeSessionID: "sess_hoff_0001",
			InstanceID:      instanceID,
			Enabled:         true,
			SwitchEpoch:     1,
		},
		Client:            devClient,
		Store:             store,
		Ledger:            ledgerMgr,
		Executor:          exec,
		PollInterval:      15 * time.Millisecond,
		HeartbeatInterval: 200 * time.Millisecond,
		ExecTimeout:       5 * time.Second,
	})
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()

	// 等任务真正进入运行中后再发起停写交接。
	<-started

	// 第一阶段：sol_ready=false -> 必须先结清旧在途任务（report:uncertain），再调用 ack-stop 进入 waiting_sol。
	resp1, err := w.HandoffToSol(context.Background(), HandoffStopRequest{
		HandoffID: handoffID,
		SolReady:  false,
	})
	if err != nil {
		t.Fatalf("HandoffToSol stage 1 failed: %v", err)
	}
	if resp1.Handoff.Stage != protocol.HandoffWaitingSol || resp1.Link.SwitchEpoch != 1 {
		t.Fatalf("expected waiting_sol epoch=1, got %+v", resp1)
	}
	if resp1.Handoff.LedgerID == "" {
		t.Fatalf("expected frozen SessionLedger uploaded before ack-stop, got empty LedgerID")
	}

	// 验证事件顺序：report:uncertain 严格早于 ack-stop。
	fakeSrv.mu.Lock()
	order := append([]string(nil), fakeSrv.ackStopOrder...)
	fakeSrv.mu.Unlock()
	uncIdx, ackIdx := -1, -1
	for i, step := range order {
		if step == "report:uncertain" && uncIdx == -1 {
			uncIdx = i
		}
		if step == "ack-stop" && ackIdx == -1 {
			ackIdx = i
		}
	}
	if uncIdx == -1 || ackIdx == -1 || uncIdx > ackIdx {
		t.Fatalf("in-flight task MUST settle via /report BEFORE /handoff/ack-stop, order=%v", order)
	}

	// 未核对 uncertain 前，尝试直接激活 Sol 必须被服务端门禁拒绝（409）。
	if _, err := w.HandoffToSol(context.Background(), HandoffStopRequest{
		HandoffID:   handoffID,
		LedgerID:    resp1.Handoff.LedgerID,
		SolReady:    true,
		ToSessionID: "codex_thread_0001",
	}); err == nil {
		t.Fatal("expected activation rejected while uncertain input is unreviewed")
	}

	// 所有者核对 uncertain 后，第二阶段激活 Sol -> activated & SwitchEpoch=2。
	fakeSrv.reviewUncertain("req_inflight_000001")
	resp2, err := w.HandoffToSol(context.Background(), HandoffStopRequest{
		HandoffID:   handoffID,
		LedgerID:    resp1.Handoff.LedgerID,
		SolReady:    true,
		ToSessionID: "codex_thread_0001",
	})
	if err != nil {
		t.Fatalf("HandoffToSol stage 2 failed: %v", err)
	}
	if resp2.Handoff.Stage != protocol.HandoffActivated || resp2.Link.SwitchEpoch != 2 || resp2.Link.Engine != protocol.EngineSol {
		t.Fatalf("expected activated epoch=2 engine=sol, got %+v", resp2)
	}

	cancel()
	<-runDone
}

type failingRegisterClient struct {
	client.DeviceClient
	onRegister func(ctx context.Context, req protocol.RegisterReq) (*protocol.LinkView, error)
}

func (f failingRegisterClient) Register(ctx context.Context, req protocol.RegisterReq) (*protocol.LinkView, error) {
	return f.onRegister(ctx, req)
}

// TestControllerEnableHoldLockRollbackOnRegisterOrPersistFailure 回归验证 M2 Review 项②：
// Controller.Enable 在 HoldLock=true 模式下若 Register 或落盘失败，必须回滚释放本次新获取的 OS 单写者锁。
func TestControllerEnableHoldLockRollbackOnRegisterOrPersistFailure(t *testing.T) {
	wsDir := t.TempDir()
	canonicalWS, err := workspace.CanonicalizeDir(wsDir)
	if err != nil {
		t.Fatalf("CanonicalizeDir: %v", err)
	}
	wsID := workspace.ComputeWorkspaceID(canonicalWS)

	// 场景 1：Client.Register 失败 -> 新获取的 OS 锁必须立即回滚释放。
	t.Run("register failure releases lock", func(t *testing.T) {
		stateDir := t.TempDir()
		store, err := state.NewStore(stateDir)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		lockMgr, err := lock.NewManager(stateDir)
		if err != nil {
			t.Fatalf("lock.NewManager: %v", err)
		}
		ctrl, err := NewController(ControllerConfig{
			Registry:    workspace.NewRegistry("yia-blog"),
			Store:       store,
			LockManager: lockMgr,
			HoldLock:    true,
			Client: failingRegisterClient{
				onRegister: func(context.Context, protocol.RegisterReq) (*protocol.LinkView, error) {
					return nil, errors.New("register rejected by server")
				},
			},
		})
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		defer func() { _ = ctrl.Close() }()

		if _, err := ctrl.Enable(context.Background(), EnableInput{
			ProjectID:       "yia-blog",
			WorkspacePath:   wsDir,
			Engine:          "claude",
			NativeSessionID: "sess_rollback_001",
		}); err == nil {
			t.Fatal("expected Enable to fail when Register returns error")
		}

		// 若锁已正确回滚，外部调用方必须能立即获取该工作区的 OS 锁。
		h, err := lockMgr.Acquire("yia-blog", wsID)
		if err != nil {
			t.Fatalf("expected OS lock rolled back after Register failure, got err=%v", err)
		}
		_ = h.Release()
	})

	// 场景 2：Register 成功但 Store.Update 落盘失败 -> 新获取的 OS 锁同样必须立即回滚释放。
	t.Run("store persist failure releases lock", func(t *testing.T) {
		stateDir := t.TempDir()
		store, err := state.NewStore(stateDir)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		lockMgr, err := lock.NewManager(stateDir)
		if err != nil {
			t.Fatalf("lock.NewManager: %v", err)
		}
		ctrl, err := NewController(ControllerConfig{
			Registry:    workspace.NewRegistry("yia-blog"),
			Store:       store,
			LockManager: lockMgr,
			HoldLock:    true,
			Client: failingRegisterClient{
				onRegister: func(_ context.Context, req protocol.RegisterReq) (*protocol.LinkView, error) {
					// 在 Register 回调期间把 state.json 占位为一个非空目录，使随后的 Store.Update 原子重命名失败。
					blockingDir := filepath.Join(stateDir, "state.json")
					if mkErr := os.MkdirAll(filepath.Join(blockingDir, "sub"), 0o700); mkErr != nil {
						return nil, mkErr
					}
					return &protocol.LinkView{
						LinkID:           req.LinkID,
						ProjectID:        req.ProjectID,
						WorkspaceID:      req.WorkspaceID,
						WorkspaceLabel:   req.WorkspaceLabel,
						Engine:           req.Engine,
						NativeSessionID:  req.NativeSessionID,
						InstanceID:       req.InstanceID,
						Enabled:          true,
						SwitchEpoch:      1,
						WriterState:      protocol.WriterIdle,
						AllowSolFallback: true,
					}, nil
				},
			},
		})
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		defer func() { _ = ctrl.Close() }()

		if _, err := ctrl.Enable(context.Background(), EnableInput{
			ProjectID:       "yia-blog",
			WorkspacePath:   wsDir,
			Engine:          "claude",
			NativeSessionID: "sess_rollback_002",
		}); err == nil {
			t.Fatal("expected Enable to fail when Store.Update fails")
		}

		h, err := lockMgr.Acquire("yia-blog", wsID)
		if err != nil {
			t.Fatalf("expected OS lock rolled back after Store.Update failure, got err=%v", err)
		}
		_ = h.Release()
	})
}

// TestWorkerRealtimeWSWakeupStreamingApprovalAndHandoff 端到端集成测试：
// 1. 轮询间隔故意拉长（10s），验证 WS input_queued 立即唤醒 Worker 领取任务；
// 2. 执行器流式输出 OnDelta / OnToolEvent 经脱敏后非阻塞上送 WS（不含本机路径与密钥）；
// 3. 任务运行期间触发 Hook -> 本地 IPC -> Daemon Bridge -> 假 WS 服务端 -> approval_decision（allow + deny）；
// 4. 服务端下发带 handoff_id 的 handoff_requested -> Worker 自动完成停写交接并调用 ack-stop。
func TestWorkerRealtimeWSWakeupStreamingApprovalAndHandoff(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	canonicalWS, _ := workspace.CanonicalizeDir(wsDir)
	wsID := workspace.ComputeWorkspaceID(canonicalWS)

	const (
		linkID     = "lnk_rt_worker_000001"
		instanceID = "inst_rt_worker_00001"
		sessionID  = "sess_rt_worker_0001"
		handoffID  = "hoff_rt_worker_00001"
	)

	fakeM1 := newFakeM1Server(linkID, instanceID, "yia-blog", wsID)
	fakeM1.link.NativeSessionID = sessionID
	fakeM1.link.Capabilities = protocol.DefaultCapabilitiesForEngine(protocol.EngineCC)

	var wsMu sync.Mutex
	var wsFrames []realtime.Event
	var wsWriter *bufio.Writer
	var wsWriteMu sync.Mutex
	var approveDecision = realtime.DecisionAllow
	wsConnected := make(chan struct{}, 2)

	writeServerWS := func(ev realtime.Event) error {
		wsWriteMu.Lock()
		defer wsWriteMu.Unlock()
		wsMu.Lock()
		w := wsWriter
		wsMu.Unlock()
		if w == nil {
			return errors.New("no ws writer")
		}
		payload, _ := json.Marshal(ev)
		hdr := []byte{0x81}
		if len(payload) <= 125 {
			hdr = append(hdr, byte(len(payload)))
		} else {
			hdr = append(hdr, 126, byte(len(payload)>>8), byte(len(payload)))
		}
		if _, err := w.Write(hdr); err != nil {
			return err
		}
		if _, err := w.Write(payload); err != nil {
			return err
		}
		return w.Flush()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/blog/v1/device/ai/link/ws", func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		wsMu.Lock()
		wsWriter = rw.Writer
		wsMu.Unlock()
		select {
		case wsConnected <- struct{}{}:
		default:
		}

		for {
			var hdr [2]byte
			if _, err := io.ReadFull(rw.Reader, hdr[:]); err != nil {
				return
			}
			op := hdr[0] & 0x0f
			length := int(hdr[1] & 0x7f)
			if length == 126 {
				var ext [2]byte
				if _, err := io.ReadFull(rw.Reader, ext[:]); err != nil {
					return
				}
				length = int(binary.BigEndian.Uint16(ext[:]))
			}
			var mask [4]byte
			if _, err := io.ReadFull(rw.Reader, mask[:]); err != nil {
				return
			}
			payload := make([]byte, length)
			if _, err := io.ReadFull(rw.Reader, payload); err != nil {
				return
			}
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
			if op == realtime.OpcodeClose {
				return
			}
			if op != realtime.OpcodeText {
				continue
			}
			var ev realtime.Event
			dec := json.NewDecoder(bytes.NewReader(payload))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&ev); err != nil {
				return
			}
			wsMu.Lock()
			wsFrames = append(wsFrames, ev)
			decVal := approveDecision
			wsMu.Unlock()

			if ev.Type == realtime.EventApprovalRequest {
				_ = writeServerWS(realtime.Event{
					Type:        realtime.EventApprovalDecision,
					LinkID:      ev.LinkID,
					SwitchEpoch: ev.SwitchEpoch,
					TS:          time.Now().UTC(),
					RequestID:   ev.RequestID,
					ApprovalID:  ev.ApprovalID,
					Decision:    decVal,
					Reason:      "ws-server-" + decVal,
					ExpiresAt:   ev.ExpiresAt,
				})
			}
		}
	})
	mux.Handle("/", fakeM1.handler())

	ts := httptest.NewServer(mux)
	defer ts.Close()

	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ledgerMgr, _ := ledger.NewManager(stateDir, nil)
	devClient, _ := client.NewHTTPClient(ts.URL, "test-token", ts.Client())

	binding := state.Binding{
		LinkID:          linkID,
		ProjectID:       "yia-blog",
		WorkspaceID:     wsID,
		WorkspaceLabel:  "yia-blog",
		LocalRoot:       canonicalWS,
		Engine:          protocol.EngineCC,
		NativeSessionID: sessionID,
		InstanceID:      instanceID,
		Enabled:         true,
		SwitchEpoch:     1,
		WriterState:     protocol.WriterIdle,
		Capabilities:    protocol.DefaultCapabilitiesForEngine(protocol.EngineCC),
	}
	_, _ = store.Update(func(st *state.LocalState) error {
		st.Bindings[linkID] = binding
		return nil
	})

	var activeW *Worker
	tunnel, err := realtime.NewTunnel(realtime.TunnelConfig{
		BaseURL: ts.URL,
		Token:   "test-token",
		BindingProvider: func() realtime.BindingInfo {
			if activeW != nil {
				b, _, _ := activeW.Snapshot()
				return realtime.BindingInfo{LinkID: b.LinkID, InstanceID: b.InstanceID, SwitchEpoch: b.SwitchEpoch}
			}
			return realtime.BindingInfo{LinkID: linkID, InstanceID: instanceID, SwitchEpoch: 1}
		},
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewTunnel: %v", err)
	}

	bridge, err := approval.NewBridge(approval.BridgeConfig{
		StateDir: stateDir,
		Binding:  binding,
		Sender:   tunnel,
		RequestIDProvider: func() string {
			if activeW != nil {
				return activeW.CurrentRequestID()
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("NewBridge: %v", err)
	}
	if err := bridge.Start(); err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	defer func() { _ = bridge.Close() }()

	hookHandler := &hook.Handler{
		Store:                store,
		Policy:               &approval.RemoteApprovalPolicy{Store: store, StateDir: stateDir},
		OuterHookTimeout:     3 * time.Second,
		InnerApprovalTimeout: 2 * time.Second,
	}
	ccCodec, _ := hook.NewCodec("claude")

	exec := &fakeExecutor{
		fn: func(ctx context.Context, req ExecRequest) (ExecResult, error) {
			// 触发流式 delta + 含本机路径与密钥的 tool_event，验证脱敏上送 WS。
			if req.OnDelta != nil {
				req.OnDelta("hello // streaming")
			}
			if req.OnToolEvent != nil {
				req.OnToolEvent("Bash", `go test D:\develop\yia-blog\secret.env Bearer my_secret_token`)
			}

			// 在执行器运行期间模拟宿主引擎触发 PreToolUse Hook（走本地 IPC -> Daemon -> WS 审批闭环）。
			preStdin := []byte(`{"session_id":"` + sessionID + `","cwd":` + mustJSONWorker(wsDir) + `,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
			resAllow := hookHandler.Handle(ctx, ccCodec, preStdin, "")
			if resAllow.ExitCode != 0 || resAllow.Decision == nil || resAllow.Decision.Decision != hook.DecisionAllow {
				return ExecResult{Status: protocol.InputFailed, Message: "expected allow from remote approval"}, nil
			}

			wsMu.Lock()
			approveDecision = realtime.DecisionDeny
			wsMu.Unlock()
			resDeny := hookHandler.Handle(ctx, ccCodec, preStdin, "")
			if resDeny.ExitCode != 0 || resDeny.Decision == nil || resDeny.Decision.Decision != hook.DecisionDeny {
				return ExecResult{Status: protocol.InputFailed, Message: "expected deny from remote approval"}, nil
			}

			return ExecResult{Status: protocol.InputCompleted, TurnID: "rt_turn_1", Answer: "done"}, nil
		},
	}

	w, err := New(Config{
		Binding:           binding,
		Client:            devClient,
		Store:             store,
		Ledger:            ledgerMgr,
		Executor:          exec,
		Realtime:          tunnel,
		ApprovalBridge:    bridge,
		PollInterval:      10 * time.Second, // 故意拉长轮询，证明本次由 WS input_queued 立即唤醒
		HeartbeatInterval: 5 * time.Second,
		ExecTimeout:       5 * time.Second,
	})
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}
	activeW = w

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()

	<-wsConnected

	// 1. 入队并推送 WS input_queued -> 毫秒级立即唤醒领取与执行。
	fakeM1.enqueue("req_rt_wakeup_00001", "verify realtime flow")
	if err := writeServerWS(realtime.Event{
		Type:        realtime.EventInputQueued,
		LinkID:      linkID,
		SwitchEpoch: 1,
		TS:          time.Now().UTC(),
		RequestID:   "req_rt_wakeup_00001",
	}); err != nil {
		t.Fatalf("push input_queued: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		fakeM1.mu.Lock()
		defer fakeM1.mu.Unlock()
		return len(fakeM1.inputs) == 1 && fakeM1.inputs[0].Status == protocol.InputCompleted
	})

	// 2. 核验 WS 收到了 stream_delta、脱敏后的 tool_event 以及 2 条 approval_request。
	waitUntil(t, 2*time.Second, func() bool {
		wsMu.Lock()
		defer wsMu.Unlock()
		var gotDelta, gotTool, gotAppr int
		for _, ev := range wsFrames {
			switch ev.Type {
			case realtime.EventStreamDelta:
				gotDelta++
			case realtime.EventToolEvent:
				gotTool++
			case realtime.EventApprovalRequest:
				gotAppr++
			}
		}
		return gotDelta >= 1 && gotTool >= 1 && gotAppr == 2
	})
	wsMu.Lock()
	for _, ev := range wsFrames {
		if ev.Type == realtime.EventToolEvent {
			if strings.Contains(ev.ToolSummary, `D:\develop`) || strings.Contains(ev.ToolSummary, "my_secret_token") {
				t.Fatalf("WS tool_event leaked path or secret: %q", ev.ToolSummary)
			}
		}
	}
	wsMu.Unlock()

	// 3. 推送带 handoff_id 与 to_session_id 的 handoff_requested -> 自动触发停写交接并推进至 epoch=2。
	fakeM1.requestHandoff(handoffID)
	if err := writeServerWS(realtime.Event{
		Type:        realtime.EventHandoffRequested,
		LinkID:      linkID,
		SwitchEpoch: 1,
		TS:          time.Now().UTC(),
		HandoffID:   handoffID,
		ToSessionID: "codex_thread_rt_001",
	}); err != nil {
		t.Fatalf("push handoff_requested: %v", err)
	}

	waitUntil(t, 3*time.Second, func() bool {
		b, _, _ := w.Snapshot()
		return b.SwitchEpoch == 2 && b.Engine == protocol.EngineSol && b.NativeSessionID == "codex_thread_rt_001"
	})

	cancel()
	<-runDone
}

func mustJSONWorker(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
