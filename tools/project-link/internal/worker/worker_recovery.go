package worker

import (
	"context"
	"yia-link/internal/client"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

func (w *Worker) persistRecovery(b state.Binding) error {
	if w.cfg.Store == nil {
		return nil
	}
	_, err := w.cfg.Store.Update(func(st *state.LocalState) error {
		current, ok := st.Bindings[b.LinkID]
		if !ok {
			current = b
		}
		current.RecoveryRequestID, current.PendingFinalReport = b.RecoveryRequestID, b.PendingFinalReport
		st.Bindings[b.LinkID] = current
		return nil
	})
	return err
}

func (w *Worker) setRecovery(req *protocol.ReportReq) error {
	copy := *req
	w.mu.Lock()
	w.binding.RecoveryRequestID = copy.RequestID
	w.binding.PendingFinalReport = &copy
	b := w.binding
	w.mu.Unlock()
	return w.persistRecovery(b)
}

func (w *Worker) setRecoveryReported() error {
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()
	b.PendingFinalReport = nil
	if err := w.persistRecovery(b); err != nil {
		return err
	}
	w.mu.Lock()
	w.binding.PendingFinalReport = nil
	w.mu.Unlock()
	return nil
}

func (w *Worker) clearRecovery() error {
	w.mu.Lock()
	b := w.binding
	w.mu.Unlock()
	b.RecoveryRequestID, b.PendingFinalReport = "", nil
	if err := w.persistRecovery(b); err != nil {
		return err
	}
	w.mu.Lock()
	w.binding.RecoveryRequestID, w.binding.PendingFinalReport = "", nil
	w.mu.Unlock()
	return nil
}

// reconcileRecovery never executes an input; it only completes its recorded receipt or verifies review.
func (w *Worker) reconcileRecovery(ctx context.Context) {
	w.recoveryMu.Lock()
	defer w.recoveryMu.Unlock()
	w.mu.Lock()
	b := w.binding
	pending := b.PendingFinalReport
	w.mu.Unlock()
	if b.RecoveryRequestID == "" {
		return
	}
	reader, ok := w.cfg.Client.(client.InputReceiptReader)
	if !ok {
		return
	}
	rCtx, cancel := context.WithTimeout(ctx, w.cfg.ReportTimeout)
	defer cancel()
	input, err := reader.InputStatus(rCtx, protocol.InputStatusReq{
		LinkID: b.LinkID, RequestID: b.RecoveryRequestID, InstanceID: b.InstanceID, SwitchEpoch: b.SwitchEpoch,
	})
	if err != nil || input == nil || input.LinkID != b.LinkID || input.RequestID != b.RecoveryRequestID || input.SwitchEpoch != b.SwitchEpoch {
		return
	}
	knownFinal := input.Status == protocol.InputCompleted || input.Status == protocol.InputFailed || input.Status == protocol.InputCancelled
	reviewed := input.Status == protocol.InputUncertain && input.ReviewedAt != nil
	if knownFinal || reviewed {
		if w.clearRecovery() == nil {
			w.ClearUncertainBlock()
			w.WakeClaim()
		}
		return
	}
	if pending == nil || (input.Status != protocol.InputClaimed && input.Status != protocol.InputRunning) {
		return
	}
	resp, err := w.cfg.Client.Report(rCtx, *pending)
	if err != nil || resp == nil || resp.Input.RequestID != b.RecoveryRequestID {
		return
	}
	if pending.Phase == protocol.InputUncertain {
		if err := w.setRecoveryReported(); err != nil {
			w.cfg.Logf("persist reported recovery failed: %v", err)
		}
		return
	}
	if err := w.clearRecovery(); err != nil {
		w.cfg.Logf("persist recovery confirmation failed: %v", err)
		return
	}
	w.ClearUncertainBlock()
	w.WakeClaim()
}
