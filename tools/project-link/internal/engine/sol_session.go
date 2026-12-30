package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/protocol"
	"yia-link/internal/worker"
)

// PrepareSession 探活并初始化 Codex app-server，按 targetThreadID 执行 thread/resume（严格校验一致）
// 或在 targetThreadID 为空时执行 thread/start 获取新 thread_id；供 Worker Sol 接力协调器在 ack-stop 前调用。
func (a *SolAdapter) PrepareSession(ctx context.Context, targetThreadID string) (string, error) {
	a.execMu.Lock()
	defer a.execMu.Unlock()

	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return "", ErrExecutorStopped
	}
	a.mu.Unlock()

	target := strings.TrimSpace(targetThreadID)
	tr, threadID, fastFail, err := a.ensureSession(ctx, target)
	if fastFail != nil {
		if tr != nil {
			a.teardownTransport(tr)
		}
		return "", errors.New(strings.TrimSpace(fastFail.Message))
	}
	if err != nil {
		if tr != nil {
			a.teardownTransport(tr)
		}
		return "", fmt.Errorf("sol prepare session failed: %w", err)
	}
	threadID = strings.TrimSpace(threadID)
	if !protocol.IsValidNativeSessionID(threadID) {
		a.teardownTransport(tr)
		return "", fmt.Errorf("sol app-server returned invalid thread_id %q", threadID)
	}
	return threadID, nil
}

func (a *SolAdapter) ensureSession(ctx context.Context, targetThreadID string) (solTransport, string, *worker.ExecResult, error) {
	a.mu.Lock()
	tr := a.transport
	activeThread := a.activeThreadID
	a.mu.Unlock()

	if tr != nil {
		if targetThreadID == "" || activeThread == targetThreadID {
			return tr, activeThread, nil, nil
		}
		// 切换到新目标 thread：在现有连接上执行 thread/resume。
		resumed, fastFail, err := a.bindThread(ctx, tr, targetThreadID)
		if fastFail != nil || err != nil {
			a.teardownTransport(tr)
			return nil, "", fastFail, err
		}
		a.mu.Lock()
		a.activeThreadID = resumed
		a.mu.Unlock()
		return tr, resumed, nil, nil
	}

	// 建立新传输（ws:// 或 stdio:// 子进程）。
	var err error
	if ep := strings.TrimSpace(a.cfg.Endpoint); ep != "" {
		tr, err = a.dialWS(ctx, ep)
		if err != nil {
			return nil, "", nil, err
		}
	} else {
		var fastFail *worker.ExecResult
		tr, fastFail, err = a.startStdioProcess()
		if fastFail != nil || err != nil {
			return nil, "", fastFail, err
		}
	}

	initCtx, cancel := context.WithTimeout(ctx, a.cfg.StartupTimeout)
	defer cancel()

	// 1. initialize + initialized 握手。
	initID := a.nextID.Add(1)
	if err := a.sendRPCRequest(initCtx, tr, initID, "initialize", map[string]any{
		"clientInfo": map[string]string{
			"name":    "yia-link",
			"version": "0.3.0",
		},
	}); err != nil {
		_ = tr.close(a.cfg.ShutdownTimeout)
		return nil, "", nil, fmt.Errorf("sol initialize send: %w", err)
	}
	if _, err := a.awaitRPCResponse(initCtx, tr, initID); err != nil {
		_ = tr.close(a.cfg.ShutdownTimeout)
		return nil, "", nil, fmt.Errorf("sol initialize response: %w", err)
	}
	if err := a.sendRPCNotification(initCtx, tr, "initialized", map[string]any{}); err != nil {
		_ = tr.close(a.cfg.ShutdownTimeout)
		return nil, "", nil, fmt.Errorf("sol initialized notify: %w", err)
	}

	// 2. 按目标 thread_id 执行 thread/resume，或新建 thread/start。
	boundThread, fastFail, err := a.bindThread(initCtx, tr, targetThreadID)
	if fastFail != nil || err != nil {
		_ = tr.close(a.cfg.ShutdownTimeout)
		return nil, "", fastFail, err
	}

	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		_ = tr.close(a.cfg.ShutdownTimeout)
		res := worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}
		return nil, "", &res, nil
	}
	a.transport = tr
	a.activeThreadID = boundThread
	a.mu.Unlock()

	return tr, boundThread, nil, nil
}

func (a *SolAdapter) bindThread(ctx context.Context, tr solTransport, targetThreadID string) (string, *worker.ExecResult, error) {
	reqID := a.nextID.Add(1)
	if targetThreadID != "" {
		if err := a.sendRPCRequest(ctx, tr, reqID, "thread/resume", map[string]any{
			"threadId": targetThreadID,
		}); err != nil {
			return "", nil, err
		}
	} else {
		params := map[string]any{}
		if strings.TrimSpace(a.cfg.WorkDir) != "" {
			params["cwd"] = a.cfg.WorkDir
		}
		if err := a.sendRPCRequest(ctx, tr, reqID, "thread/start", params); err != nil {
			return "", nil, err
		}
	}

	resp, err := a.awaitRPCResponse(ctx, tr, reqID)
	if err != nil {
		var rpcErr *rpcCallError
		if errors.As(err, &rpcErr) {
			res := worker.ExecResult{
				Status:  protocol.InputFailed,
				Message: fmt.Sprintf("%v: %s", ErrResumeTargetNotFound, rpcErr.Error()),
			}
			return "", &res, nil
		}
		return "", nil, err
	}

	var parsed struct {
		ThreadID string `json:"threadId"`
		Thread   *struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(resp, &parsed); err != nil {
		return "", nil, fmt.Errorf("decode sol thread response: %w", err)
	}
	gotID := strings.TrimSpace(parsed.ThreadID)
	if gotID == "" && parsed.Thread != nil {
		gotID = strings.TrimSpace(parsed.Thread.ID)
	}
	if gotID == "" {
		res := worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: "sol app-server returned empty thread_id",
		}
		return "", &res, nil
	}
	if targetThreadID != "" && gotID != targetThreadID {
		res := worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("%v: expected thread_id %q, got %q", ErrSessionIDMismatch, targetThreadID, gotID),
		}
		return "", &res, nil
	}
	return gotID, nil, nil
}

func (a *SolAdapter) teardownTransport(tr solTransport) {
	if tr == nil {
		return
	}
	a.mu.Lock()
	if a.transport == tr {
		a.transport = nil
		a.activeThreadID = ""
	}
	a.mu.Unlock()
	_ = tr.close(a.cfg.ShutdownTimeout)
}
