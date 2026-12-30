package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/protocol"
	"yia-link/internal/worker"
)

func (r *NDJSONRunner) ensureProcess(ctx context.Context, targetSessionID string) (*ndjsonProcess, *worker.ExecResult, error) {
	r.procMu.Lock()
	existing := r.proc
	r.procMu.Unlock()

	if existing != nil {
		// 检查子进程是否仍存活且匹配目标会话。
		select {
		case <-existing.waitDone:
			r.teardownProcess(existing)
		default:
			if targetSessionID == "" || existing.sessionID == "" || existing.sessionID == targetSessionID {
				return existing, nil, nil
			}
			r.teardownProcess(existing)
		}
	}

	cmdName := strings.TrimSpace(r.cfg.Command)
	if cmdName == "" {
		cmdName = r.cfg.Codec.DefaultCommand()
	}
	resolved, err := ResolveExecutable(cmdName, r.cfg.ResolveOpts)
	if err != nil {
		res := worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("resolve %s executable failed: %v", r.cfg.Codec.Engine(), err),
		}
		return nil, &res, nil
	}

	args := make([]string, 0, len(r.cfg.PreArgs)+8)
	args = append(args, r.cfg.PreArgs...)
	args = append(args, r.cfg.Codec.BuildArgs(targetSessionID)...)

	procCtx, cancelProc := context.WithCancel(context.Background())
	cmd := buildCommand(procCtx, resolved, args, r.cfg.WorkDir, r.cfg.Env)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		cancelProc()
		return nil, nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		cancelProc()
		return nil, nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrBuf := &boundedBuffer{limit: maxCapturedStderrBytes}
	cmd.Stderr = stderrBuf
	var fatal chan error
	if r.cfg.Codec.Engine() == protocol.EngineCC {
		fatal = make(chan error, 1)
		cmd.Stderr = &claudeDiagnosticStderr{buffer: stderrBuf, fatal: fatal}
	}

	tree, err := startProcessTree(cmd)
	if err != nil {
		cancelProc()
		return nil, nil, fmt.Errorf("start %s: %w", resolved, err)
	}

	proc := &ndjsonProcess{
		cmd:        cmd,
		stdin:      stdinPipe,
		lines:      make(chan readLineResult, 64),
		waitDone:   make(chan error, 1),
		stderr:     stderrBuf,
		fatal:      fatal,
		sessionID:  targetSessionID,
		cancelProc: cancelProc,
		tree:       tree,
	}

	go readNDJSONOutput(procCtx, proc, stdoutPipe)

	go func() {
		proc.waitDone <- cmd.Wait()
		close(proc.waitDone)
	}()

	// 执行引擎专属启动握手（agy 等 init，claude 发 control_request(initialize)）。
	hsCtx, hsCancel := context.WithTimeout(ctx, r.cfg.StartupTimeout)
	observedID, hsErr := r.cfg.Codec.Handshake(hsCtx, proc, targetSessionID)
	hsCancel()
	if hsErr != nil {
		stderrMsg := proc.stderr.String()
		_ = proc.stop(r.cfg.ShutdownTimeout)
		if errors.Is(hsErr, ErrResumeTargetNotFound) || errors.Is(hsErr, ErrSessionIDMismatch) {
			res := worker.ExecResult{
				Status:  protocol.InputFailed,
				Message: hsErr.Error(),
			}
			return nil, &res, nil
		}
		if stderrMsg != "" && !errors.Is(hsErr, ErrTerminalDiagnostic) {
			return nil, nil, fmt.Errorf("%w (%s)", hsErr, stderrMsg)
		}
		return nil, nil, hsErr
	}
	if observedID != "" {
		proc.sessionID = observedID
	}

	r.procMu.Lock()
	if r.stopped {
		r.procMu.Unlock()
		_ = proc.stop(r.cfg.ShutdownTimeout)
		res := worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}
		return nil, &res, nil
	}
	r.proc = proc
	r.procMu.Unlock()

	return proc, nil, nil
}

func (r *NDJSONRunner) teardownProcess(proc *ndjsonProcess) {
	if proc == nil {
		return
	}
	r.procMu.Lock()
	if r.proc == proc {
		r.proc = nil
	}
	r.procMu.Unlock()
	_ = proc.stop(r.cfg.ShutdownTimeout)
}
