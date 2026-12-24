package worker

import (
	"context"
	"strings"
	"sync"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
)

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
