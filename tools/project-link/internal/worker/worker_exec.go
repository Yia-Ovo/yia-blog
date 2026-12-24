package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
)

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
