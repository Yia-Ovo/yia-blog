package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
	"yia-link/internal/studymemory"
)

func (w *Worker) executeClaimedTask(runCtx context.Context, task claimedTask) {
	source := task.input.Source
	if source == "" {
		source = protocol.SourceMobile
	}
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
		w.cfg.TerminalHub.PublishTurnStarted(source, task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content)
	}

	// 第二步：启动 running -> running 定时续租协程，支撑长耗时任务。
	renewCtx, renewCancel := context.WithCancel(context.Background())
	renewDone := make(chan struct{})
	// 续租固定使用启动时的身份快照，不能与执行准备共享可重新赋值的局部变量。
	go func(renewBinding state.Binding) {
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
					LinkID:      renewBinding.LinkID,
					RequestID:   task.input.RequestID,
					InstanceID:  renewBinding.InstanceID,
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
	}(b)

	// 第三步：派生独立超时上下文，先在锁外准备训练版本，再消费即将执行的接力前缀。
	execCtx, execCancel := context.WithTimeout(runCtx, w.cfg.ExecTimeout)
	content := task.input.Content
	memoryCommand := w.cfg.MemoryCommand != nil && strings.TrimSpace(task.input.Content) == "长期记忆化" && len(task.input.AttachmentIDs) == 0
	w.mu.Lock()
	w.execCancel = execCancel
	exec := w.executor
	executionBinding := w.binding
	w.mu.Unlock()

	var (
		res           ExecResult
		execErr       error
		sentReference bool
	)
	handled := false
	if memoryCommand {
		res, handled, execErr = w.cfg.MemoryCommand(execCtx, executionBinding, task.input)
	}
	if handled {
		// 口令只保存共享训练状态，不启动模型，不消费接力前缀。
	} else if exec == nil {
		execErr = errors.New("worker has nil engine executor")
	} else {
		studyReference := ""
		var prepareErr error
		if w.cfg.StudyPrepare != nil {
			studyReference, prepareErr = w.cfg.StudyPrepare(execCtx, executionBinding, task.input)
		}
		if prepareErr == nil {
			prepareErr = execCtx.Err()
		}
		if prepareErr != nil {
			res = ExecResult{Status: protocol.InputFailed, Message: "训练记忆准备失败，模型未启动：" + prepareErr.Error()}
		} else {
			reference := w.prepareInputReference(execCtx, executionBinding, task.epoch)
			sentReference = reference != ""
			content, prepareErr = w.preparedExecutionContent(execCtx, task, executionBinding, reference, studyReference, memoryCommand)
			if prepareErr != nil {
				res = ExecResult{Status: protocol.InputFailed, Message: "执行准备已变化，模型未启动：" + prepareErr.Error()}
			} else {
				res, execErr = exec.Execute(execCtx, ExecRequest{
					LinkID:          executionBinding.LinkID,
					RequestID:       task.input.RequestID,
					SwitchEpoch:     task.epoch,
					Sequence:        task.input.Sequence,
					Engine:          executionBinding.Engine,
					NativeSessionID: executionBinding.NativeSessionID,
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
							LinkID:      executionBinding.LinkID,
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
							LinkID:      executionBinding.LinkID,
							SwitchEpoch: task.epoch,
							TS:          time.Now().UTC(),
							RequestID:   task.input.RequestID,
							ToolName:    cleanName,
							ToolSummary: cleanSummary,
						})
					},
				})
			}
		}
	}

	if !handled && execErr == nil && res.Status == protocol.InputCompleted && w.cfg.StudyTurn != nil {
		if err := w.cfg.StudyTurn(execCtx, executionBinding, task.input, res.Answer); err != nil {
			var archived *studymemory.ArchiveOnlyError
			var persisted *studymemory.PersistedError
			if errors.As(err, &archived) || errors.As(err, &persisted) {
				res.Message = err.Error()
				w.cfg.Logf("study memory already persisted: %v", err)
			} else {
				res.Message = "回答已完成，长期记忆同步待重连后补传；不重复执行本轮模型。"
				w.cfg.Logf("study memory synchronization pending: %v", err)
			}
		}
	}
	if !handled && execErr == nil && res.Answer == "" && (res.Status == protocol.InputFailed || res.Status == protocol.InputCancelled) && w.cfg.StudyAbort != nil {
		if err := w.cfg.StudyAbort(execCtx, executionBinding, task.input); err != nil {
			res.Message += "；本机训练准备记录清理未完成。"
			w.cfg.Logf("study preparation cleanup warning: %v", err)
		}
	}
	if sentReference && (execErr != nil || res.Status != protocol.InputCompleted) {
		w.forgetUnacceptedReference(task.epoch)
	}
	execCancel()
	w.mu.Lock()
	w.execCancel = nil
	w.mu.Unlock()

	// 先完全停掉续租协程再上报终态，彻底杜绝续租与终态上报竞态。
	renewCancel()
	<-renewDone

	phase, turnID, answer, message, isUncertain := classifyOutcome(res, execErr)
	reportErr := w.reportFinal(task, phase, turnID, answer, message)
	if reportErr != nil {
		isUncertain = true
	}
	if w.cfg.TerminalHub != nil {
		w.cfg.TerminalHub.PublishTurnFinished(source, task.input.RequestID, task.input.Sequence, task.epoch, task.input.Content, phase, answer, message, isUncertain)
	}
	if isUncertain {
		w.mu.Lock()
		w.lastUncertainItem = fmt.Sprintf("%s: %s", task.input.RequestID, strings.TrimSpace(message))
		w.mu.Unlock()
	}
	w.finishInFlight(isUncertain)
}

// preparedExecutionContent 仅在模型即将执行时消费前缀；共享训练版本置于其他历史之后。
func (w *Worker) preparedExecutionContent(ctx context.Context, task claimedTask, binding state.Binding, reference, studyReference string, memoryCommand bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	w.mu.Lock()
	if task.epoch != w.binding.SwitchEpoch || w.stopping || w.uncertainBlocked {
		w.mu.Unlock()
		return "", errors.New("worker binding is no longer executable")
	}
	handoff := ""
	if !memoryCommand && w.pendingHandoffPrefix != "" {
		if binding.Engine == protocol.EngineSol && task.epoch == w.pendingHandoffEpoch {
			handoff = w.pendingHandoffPrefix
			w.pendingHandoffPrefix, w.pendingHandoffEpoch = "", 0
		} else if task.epoch > w.pendingHandoffEpoch {
			w.pendingHandoffPrefix, w.pendingHandoffEpoch = "", 0
		}
	}
	w.mu.Unlock()
	content := task.input.Content
	if studyReference == "" {
		if handoff != "" {
			content = handoff + "\n\n[USER INPUT]\n" + content
		}
		if reference != "" {
			content = reference + "\n\n[CURRENT USER INPUT]\n" + content
		}
		return content, nil
	}
	parts := []string{}
	if reference != "" {
		parts = append(parts, reference)
	}
	if handoff != "" {
		parts = append(parts, handoff)
	}
	parts = append(parts, "【本轮训练记忆，以这个准备版本为准】\n"+studyReference)
	return strings.Join(parts, "\n\n") + "\n\n[CURRENT USER INPUT]\n" + content, nil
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

func (w *Worker) reportFinal(task claimedTask, phase, turnID, answer, message string) error {
	w.recoveryMu.Lock()
	defer w.recoveryMu.Unlock()
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), w.cfg.ReportTimeout)
	defer cancel()

	req := protocol.ReportReq{
		LinkID:      b.LinkID,
		RequestID:   task.input.RequestID,
		InstanceID:  b.InstanceID,
		SwitchEpoch: task.epoch,
		Lease:       task.lease,
		Phase:       phase,
		TurnID:      turnID,
		Answer:      answer,
		Message:     message,
	}
	if err := w.setRecovery(&req); err != nil {
		w.cfg.Logf("persist final report failed: %v", err)
		return err
	}
	_, err := w.cfg.Client.Report(ctx, req)
	if err != nil {
		w.cfg.Logf("final report (%s) failed: %v", phase, err)
		return err
	}
	if phase != protocol.InputUncertain {
		return w.clearRecovery()
	}
	return w.setRecoveryReported()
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
