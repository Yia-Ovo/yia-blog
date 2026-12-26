package worker

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/terminal"
)

type serialCheckClient struct {
	mu          sync.Mutex
	mobileQueue []protocol.InputView
	mirrorReqs  []protocol.MirrorInputReq
	reportReqs  []protocol.ReportReq
	nextSeq     uint64
	receipts    map[string]protocol.InputView
}

func (c *serialCheckClient) Register(context.Context, protocol.RegisterReq) (*protocol.LinkView, error) {
	return nil, nil
}
func (c *serialCheckClient) Disable(context.Context, protocol.DeviceDisableReq) (*protocol.LinkView, error) {
	return nil, nil
}
func (c *serialCheckClient) Heartbeat(context.Context, protocol.HeartbeatReq) (*protocol.LinkView, error) {
	return &protocol.LinkView{}, nil
}
func (c *serialCheckClient) MirrorInput(_ context.Context, req protocol.MirrorInputReq) (*protocol.InputView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mirrorReqs = append(c.mirrorReqs, req)
	if req.Status == protocol.InputQueued {
		for i := range c.mobileQueue {
			if c.mobileQueue[i].Sequence == 0 {
				c.nextSeq++
				c.mobileQueue[i].Sequence = c.nextSeq
			}
		}
		c.nextSeq++
	}
	input := protocol.InputView{
		RequestID:   req.RequestID,
		LinkID:      req.LinkID,
		SwitchEpoch: req.SwitchEpoch,
		Sequence:    c.nextSeq,
		Source:      "terminal",
		Content:     req.Content,
		Status:      req.Status,
	}
	if req.Status == protocol.InputQueued {
		c.mobileQueue = append(c.mobileQueue, input)
	}
	if c.receipts == nil {
		c.receipts = map[string]protocol.InputView{}
	}
	c.receipts[req.RequestID] = input
	return &input, nil
}
func (c *serialCheckClient) Claim(context.Context, protocol.ClaimReq) (*protocol.ClaimResp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.mobileQueue) == 0 {
		return &protocol.ClaimResp{}, nil
	}
	next := c.mobileQueue[0]
	c.mobileQueue = c.mobileQueue[1:]
	if next.Sequence == 0 {
		c.nextSeq++
		next.Sequence = c.nextSeq
	}
	return &protocol.ClaimResp{Input: &next, Lease: "lease_test_0001"}, nil
}
func (c *serialCheckClient) Report(_ context.Context, req protocol.ReportReq) (*protocol.ReportResp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reportReqs = append(c.reportReqs, req)
	if c.receipts == nil {
		c.receipts = map[string]protocol.InputView{}
	}
	input := c.receipts[req.RequestID]
	input.RequestID, input.LinkID, input.SwitchEpoch, input.Status = req.RequestID, req.LinkID, req.SwitchEpoch, req.Phase
	c.receipts[req.RequestID] = input
	return &protocol.ReportResp{Input: protocol.InputView{RequestID: req.RequestID, Status: req.Phase}}, nil
}

func (c *serialCheckClient) InputStatus(_ context.Context, req protocol.InputStatusReq) (*protocol.InputView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	input := c.receipts[req.RequestID]
	return &input, nil
}
func (c *serialCheckClient) UploadLedger(context.Context, protocol.LedgerReq) (*protocol.SessionLedgerView, error) {
	return nil, nil
}
func (c *serialCheckClient) AckStopHandoff(context.Context, protocol.AckStopReq) (*protocol.AckStopResp, error) {
	return nil, nil
}

type serialSpyExecutor struct {
	running   atomic.Int32
	maxActive atomic.Int32
	failNext  atomic.Bool
	mu        sync.Mutex
	order     []string
}

func (e *serialSpyExecutor) Execute(_ context.Context, req ExecRequest) (ExecResult, error) {
	cur := e.running.Add(1)
	defer e.running.Add(-1)
	for {
		prev := e.maxActive.Load()
		if cur <= prev || e.maxActive.CompareAndSwap(prev, cur) {
			break
		}
	}
	e.mu.Lock()
	e.order = append(e.order, req.Content)
	e.mu.Unlock()

	if e.failNext.Swap(false) {
		return ExecResult{}, errors.New("simulated mid-turn crash")
	}
	if req.OnToolEvent != nil {
		req.OnToolEvent("Read", "main.go")
	}
	if req.OnDelta != nil {
		req.OnDelta("reply:" + req.Content)
	}
	time.Sleep(35 * time.Millisecond)
	return ExecResult{
		Status:  protocol.InputCompleted,
		Answer:  "reply:" + req.Content,
		Message: "ok",
	}, nil
}

func (e *serialSpyExecutor) Stop(context.Context) error { return nil }

func TestWorkerUnifiedSerialQueueTerminalAndMobileSync(t *testing.T) {
	dir := t.TempDir()
	binding := state.Binding{
		LinkID:          "lnk_workersync000001",
		ProjectID:       "yia-blog",
		WorkspaceID:     "ws_workersync001",
		WorkspaceLabel:  "yia-blog",
		Engine:          protocol.EngineCC,
		NativeSessionID: "03fab8d5-b43b-45e6-8368-3c7c9c75d874",
		InstanceID:      "inst_workersync00001",
		Enabled:         true,
		SwitchEpoch:     1,
		WriterState:     protocol.WriterIdle,
	}

	devClient := &serialCheckClient{
		mobileQueue: []protocol.InputView{
			{
				RequestID:   "req_mobile_000000000001",
				LinkID:      binding.LinkID,
				SwitchEpoch: 1,
				Source:      "mobile",
				Content:     "from-mobile",
			},
		},
	}
	exec := &serialSpyExecutor{}
	hub, err := terminal.NewHub(terminal.HubConfig{StateDir: dir, Binding: binding})
	if err != nil {
		t.Fatalf("new hub: %v", err)
	}
	if err := hub.Start(); err != nil {
		t.Fatalf("start hub: %v", err)
	}
	defer func() { _ = hub.Close() }()

	w, err := New(Config{
		Binding:           binding,
		Client:            devClient,
		Executor:          exec,
		TerminalHub:       hub,
		PollInterval:      20 * time.Millisecond,
		HeartbeatInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("new worker: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-runDone
	}()

	// Submit a terminal message while mobile message is also being processed.
	desc, err := terminal.LoadDescriptor(dir, binding.LinkID)
	if err != nil {
		t.Fatalf("load desc: %v", err)
	}
	cli, err := terminal.NewClient(*desc)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if _, err := cli.Send(context.Background(), "from-terminal"); err != nil {
		t.Fatalf("terminal send: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := cli.Status(context.Background())
		if err == nil && len(snap.RecentTurns) >= 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	if exec.maxActive.Load() != 1 {
		t.Fatalf("expected strictly serial execution (maxActive=1), got %d", exec.maxActive.Load())
	}

	snap, err := cli.Status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(snap.RecentTurns) != 2 {
		t.Fatalf("expected 2 unified turns in terminal snapshot, got %d (%+v)", len(snap.RecentTurns), snap.RecentTurns)
	}
	sources := map[string]bool{}
	for _, turn := range snap.RecentTurns {
		sources[turn.Source] = true
		if turn.Status != protocol.InputCompleted {
			t.Fatalf("expected completed turn, got %+v", turn)
		}
	}
	if !sources["mobile"] || !sources["terminal"] {
		t.Fatalf("expected both mobile and terminal turns in unified stream, got %+v", snap.RecentTurns)
	}

	// The terminal is accepted into the same queue; both sources then use Claim/Report.
	devClient.mu.Lock()
	var sawRunning, sawCompleted bool
	for _, m := range devClient.reportReqs {
		if m.Phase == protocol.InputRunning {
			sawRunning = true
		}
		if m.Phase == protocol.InputCompleted && m.Answer == "reply:from-terminal" {
			sawCompleted = true
		}
	}
	devClient.mu.Unlock()
	if !sawRunning || !sawCompleted {
		t.Fatalf("expected unified Report running->completed; sawRunning=%v sawCompleted=%v", sawRunning, sawCompleted)
	}
	exec.mu.Lock()
	if len(exec.order) < 2 || exec.order[0] != "from-mobile" || exec.order[1] != "from-terminal" {
		t.Errorf("accepted input order changed: %v", exec.order)
	}
	exec.mu.Unlock()

	// Verify uncertain failure blocks further terminal submissions (fail-closed, no replay).
	exec.failNext.Store(true)
	if _, err := cli.Send(context.Background(), "trigger-uncertain"); err != nil {
		t.Fatalf("send trigger-uncertain: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s, err := cli.Status(context.Background())
		if err == nil && s.UncertainBlocked {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := cli.Send(context.Background(), "must-be-blocked"); err == nil {
		t.Fatal("expected terminal send rejected while uncertainBlocked is true")
	}
}
