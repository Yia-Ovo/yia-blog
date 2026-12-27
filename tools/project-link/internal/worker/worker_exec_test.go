package worker

import (
	"context"
	"testing"
	"time"

	"yia-link/internal/client"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type bindingSnapshotReportClient struct {
	client.DeviceClient
	report func(context.Context, protocol.ReportReq) (*protocol.ReportResp, error)
}

func (c bindingSnapshotReportClient) Report(ctx context.Context, req protocol.ReportReq) (*protocol.ReportResp, error) {
	return c.report(ctx, req)
}

// TestWorkerLeaseRenewalKeepsStartBindingSnapshot 确保续租持有启动身份，执行准备独立读取最新绑定。
func TestWorkerLeaseRenewalKeepsStartBindingSnapshot(t *testing.T) {
	initial := state.Binding{
		LinkID:          "lnk_snapshot_000001",
		InstanceID:      "inst_snapshot_00001",
		Engine:          protocol.EngineCC,
		NativeSessionID: "sess_snapshot_initial",
		SwitchEpoch:     1,
	}
	updated := initial
	updated.InstanceID = "inst_snapshot_00002"
	updated.NativeSessionID = "sess_snapshot_updated"

	renewed := make(chan protocol.ReportReq, 1)
	completed := make(chan protocol.ReportReq, 1)
	var w *Worker
	cli := bindingSnapshotReportClient{
		report: func(ctx context.Context, req protocol.ReportReq) (*protocol.ReportResp, error) {
			switch {
			case req.Phase == protocol.InputRunning && req.Message == "execution started":
				// 启动报告返回前更新绑定，确定地隔开启动快照与执行快照。
				w.mu.Lock()
				w.binding = updated
				w.mu.Unlock()
			case req.Phase == protocol.InputRunning && req.Message == "lease renewed":
				select {
				case renewed <- req:
				default:
				}
			case req.Phase == protocol.InputCompleted:
				completed <- req
			}
			return &protocol.ReportResp{}, nil
		},
	}
	exec := &fakeExecutor{
		fn: func(ctx context.Context, req ExecRequest) (ExecResult, error) {
			if req.NativeSessionID != updated.NativeSessionID {
				t.Errorf("executor must use refreshed binding, got session %q", req.NativeSessionID)
			}
			select {
			case renewal := <-renewed:
				if renewal.LinkID != initial.LinkID || renewal.InstanceID != initial.InstanceID {
					t.Errorf("renewal must keep start binding: got link=%q instance=%q", renewal.LinkID, renewal.InstanceID)
				}
				if renewal.RequestID != "req_snapshot_00001" || renewal.SwitchEpoch != 1 || renewal.Lease != "lease_snapshot" {
					t.Errorf("renewal changed claimed task identity: %+v", renewal)
				}
				return ExecResult{Status: protocol.InputCompleted, Answer: "done"}, nil
			case <-ctx.Done():
				return ExecResult{}, ctx.Err()
			}
		},
	}
	var err error
	w, err = New(Config{
		Binding:            initial,
		Client:             cli,
		Executor:           exec,
		LeaseRenewInterval: time.Millisecond,
		ExecTimeout:        3 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	w.executeClaimedTask(context.Background(), claimedTask{
		input: protocol.InputView{RequestID: "req_snapshot_00001", Content: "continue"},
		lease: "lease_snapshot",
		epoch: 1,
	})
	select {
	case report := <-completed:
		if report.Answer != "done" || report.InstanceID != updated.InstanceID {
			t.Fatalf("unexpected final report: %+v", report)
		}
	default:
		t.Fatal("expected completed report after renewal")
	}
}
