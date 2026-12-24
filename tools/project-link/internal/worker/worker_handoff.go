package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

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
//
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
