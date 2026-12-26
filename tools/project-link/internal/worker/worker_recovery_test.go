package worker

import (
	"context"
	"errors"
	"testing"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type lostFinalClient struct {
	serialCheckClient
	lost  bool
	input protocol.InputView
}

func (c *lostFinalClient) Heartbeat(context.Context, protocol.HeartbeatReq) (*protocol.LinkView, error) {
	return &protocol.LinkView{WriterState: protocol.WriterRunning}, nil
}
func (c *lostFinalClient) InputStatus(context.Context, protocol.InputStatusReq) (*protocol.InputView, error) {
	cp := c.input
	return &cp, nil
}
func (c *lostFinalClient) Report(_ context.Context, req protocol.ReportReq) (*protocol.ReportResp, error) {
	if c.lost {
		return nil, errors.New("final receipt was not accepted")
	}
	c.input.Status = req.Phase
	return &protocol.ReportResp{Input: c.input}, nil
}

func TestLostFinalRunningHeartbeatRequiresExactReviewAndSurvivesRestart(t *testing.T) {
	b := state.Binding{LinkID: "lnk_recovery_test_001", InstanceID: "inst_recovery_test01", ProjectID: "yia-blog", WorkspaceID: "ws_recovery_test", Enabled: true, SwitchEpoch: 1, WriterState: protocol.WriterIdle}
	store, err := state.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &lostFinalClient{lost: true, input: protocol.InputView{LinkID: b.LinkID, RequestID: "req_recovery_test_001", SwitchEpoch: 1, Status: protocol.InputRunning}}
	e := &serialSpyExecutor{}
	w, err := New(Config{Binding: b, Client: c, Executor: e, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	task := claimedTask{input: c.input, lease: "lease_recovery_test", epoch: 1}
	if err := w.reportFinal(task, protocol.InputUncertain, "", "", "unknown tools result"); err == nil {
		t.Fatal("expected lost final receipt")
	}
	w.finishInFlight(true)
	w.sendHeartbeat(context.Background())
	_, _, blocked := w.Snapshot()
	if !blocked {
		t.Fatal("running heartbeat washed unknown result")
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(Config{Binding: saved.Bindings[b.LinkID], Client: c, Executor: e, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	_, _, blocked = restarted.Snapshot()
	if !blocked {
		t.Fatal("restart lost pending final receipt")
	}
	c.lost = false
	restarted.sendHeartbeat(context.Background())
	_, _, blocked = restarted.Snapshot()
	if !blocked || c.input.Status != protocol.InputUncertain {
		t.Fatal("final catch-up must keep unreviewed uncertain blocked")
	}
	now := time.Now()
	c.input.ReviewedAt = &now
	restarted.sendHeartbeat(context.Background())
	_, _, blocked = restarted.Snapshot()
	if blocked {
		t.Fatal("exact reviewed receipt did not release block")
	}
	if len(e.order) != 0 {
		t.Fatalf("recovery replayed input: %v", e.order)
	}
}

func TestDifferentInputReceiptCannotReleaseLocalBlock(t *testing.T) {
	b := state.Binding{LinkID: "lnk_recovery_test_002", InstanceID: "inst_recovery_test02", Enabled: true, SwitchEpoch: 1, RecoveryRequestID: "req_recovery_test_002"}
	now := time.Now()
	c := &lostFinalClient{input: protocol.InputView{LinkID: b.LinkID, RequestID: "req_recovery_other_01", SwitchEpoch: 1, Status: protocol.InputUncertain, ReviewedAt: &now}}
	w, err := New(Config{Binding: b, Client: c, Executor: &serialSpyExecutor{}})
	if err != nil {
		t.Fatal(err)
	}
	w.sendHeartbeat(context.Background())
	_, _, blocked := w.Snapshot()
	if !blocked {
		t.Fatal("another input receipt released local block")
	}
}
