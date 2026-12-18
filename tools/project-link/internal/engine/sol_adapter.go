package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/worker"
)

// SolAdapterConfig 配置 Codex (Sol) app-server JSON-RPC 适配器（支持 stdio 与 ws 传输）。
type SolAdapterConfig struct {
	Command         string // 默认 "codex"，经 ResolveExecutable 显式解析 .exe/.cmd（拒绝 .ps1）
	PreArgs         []string
	Env             []string
	WorkDir         string
	Endpoint        string // 可选 ws://127.0.0.1:<port> 端点；为空时默认使用 stdio:// 子进程模式
	BearerToken     string // 可选 ws 认证 Bearer Token
	StartupTimeout  time.Duration
	ShutdownTimeout time.Duration
	ResolveOpts     ResolveOptions
}

type jsonRPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type solTransport interface {
	writeMessage(ctx context.Context, payload []byte) error
	readMessage(ctx context.Context) ([]byte, error)
	close(grace time.Duration) error
	stderrSummary() string
}

type solStdioTransport struct {
	proc *ndjsonProcess
}

func (t *solStdioTransport) writeMessage(_ context.Context, payload []byte) error {
	return t.proc.writeLine(payload)
}

func (t *solStdioTransport) readMessage(ctx context.Context) ([]byte, error) {
	return t.proc.readLine(ctx)
}

func (t *solStdioTransport) close(grace time.Duration) error {
	return t.proc.stop(grace)
}

func (t *solStdioTransport) stderrSummary() string {
	return t.proc.stderr.String()
}

type solWSTransport struct {
	conn *realtime.Conn
}

func (t *solWSTransport) writeMessage(ctx context.Context, payload []byte) error {
	to := 8 * time.Second
	if d, ok := ctx.Deadline(); ok {
		if rem := time.Until(d); rem > 0 && rem < to {
			to = rem
		}
	}
	return t.conn.WriteText(payload, to)
}

func (t *solWSTransport) readMessage(ctx context.Context) ([]byte, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		to := 30 * time.Second
		if d, ok := ctx.Deadline(); ok {
			if rem := time.Until(d); rem > 0 && rem < to {
				to = rem
			}
		}
		op, payload, err := t.conn.ReadFrame(to)
		if err != nil {
			return nil, err
		}
		switch op {
		case realtime.OpcodePing:
			_ = t.conn.WritePong(payload, 5*time.Second)
		case realtime.OpcodePong:
		case realtime.OpcodeClose:
			_ = t.conn.WriteFrame(realtime.OpcodeClose, payload, 5*time.Second)
			return nil, realtime.ErrCloseReceived
		case realtime.OpcodeText:
			return payload, nil
		}
	}
}

func (t *solWSTransport) close(_ time.Duration) error {
	_ = t.conn.WriteClose(1000, "shutdown", time.Second)
	return t.conn.Close()
}

func (t *solWSTransport) stderrSummary() string {
	return ""
}

// SolAdapter 实现 Codex app-server JSON-RPC 2.0（stdio / ws）适配器并满足 worker.EngineExecutor：
// - 显式解析 codex.exe / codex.cmd，拒绝 codex.ps1；
// - 支持按目标 thread_id 续跑（thread/resume）或新建（thread/start）并严格校验返回的 thread_id 一致；
// - 实时透传流式 delta 与工具事件，异常中断/超时转 uncertain 禁重放，Stop() 后彻底停写。
type SolAdapter struct {
	cfg    SolAdapterConfig
	execMu sync.Mutex

	mu             sync.Mutex
	transport      solTransport
	activeThreadID string
	stopped        bool
	nextID         atomic.Int64
}

// NewSolAdapter 创建 Sol (Codex app-server) 适配器。
func NewSolAdapter(cfg SolAdapterConfig) *SolAdapter {
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = defaultStartupTimeout
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = defaultShutdownTimeout
	}
	return &SolAdapter{cfg: cfg}
}

// ActiveThreadID 返回当前已绑定/新建的 Codex thread_id（线程安全）。
func (a *SolAdapter) ActiveThreadID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeThreadID
}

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

// Execute 实现 worker.EngineExecutor。
func (a *SolAdapter) Execute(ctx context.Context, req worker.ExecRequest) (worker.ExecResult, error) {
	a.execMu.Lock()
	defer a.execMu.Unlock()

	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}, nil
	}
	a.mu.Unlock()

	tr, threadID, fastFail, err := a.ensureSession(ctx, strings.TrimSpace(req.NativeSessionID))
	if fastFail != nil {
		return *fastFail, nil
	}
	if err != nil {
		return worker.ExecResult{
			Status:  protocol.InputUncertain,
			Message: fmt.Sprintf("sol app-server connect/init failed: %v", err),
		}, err
	}

	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		a.teardownTransport(tr)
		return worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}, nil
	}
	a.mu.Unlock()

	// 发送 turn/start。
	turnReqID := a.nextID.Add(1)
	turnParams := map[string]any{
		"threadId": threadID,
		"input": []map[string]any{
			{"type": "text", "text": req.Content},
		},
	}
	if err := a.sendRPCRequest(ctx, tr, turnReqID, "turn/start", turnParams); err != nil {
		a.teardownTransport(tr)
		return worker.ExecResult{
			Status:  protocol.InputUncertain,
			Message: fmt.Sprintf("sol turn/start send failed: %v", err),
		}, err
	}

	var answerBuf strings.Builder
	turnID := ""
	targetThread := strings.TrimSpace(req.NativeSessionID)

	for {
		raw, err := tr.readMessage(ctx)
		if err != nil {
			stderrMsg := tr.stderrSummary()
			a.teardownTransport(tr)
			msg := fmt.Sprintf("sol app-server stream interrupted: %v", err)
			if stderrMsg != "" {
				msg += " (" + stderrMsg + ")"
			}
			return worker.ExecResult{
				Status:  protocol.InputUncertain,
				TurnID:  turnID,
				Answer:  answerBuf.String(),
				Message: msg,
			}, err
		}

		var msg jsonRPCMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		// 处理 turn/start 的 RPC 响应。
		if len(msg.ID) > 0 && msg.Method == "" {
			if rpcIDMatches(msg.ID, turnReqID) {
				if msg.Error != nil {
					return worker.ExecResult{
						Status:  protocol.InputFailed,
						Message: fmt.Sprintf("sol turn/start error (%d): %s", msg.Error.Code, msg.Error.Message),
					}, nil
				}
				var startResp struct {
					TurnID   string `json:"turnId"`
					ThreadID string `json:"threadId"`
					Turn     *struct {
						ID string `json:"id"`
					} `json:"turn"`
				}
				if json.Unmarshal(msg.Result, &startResp) == nil {
					if startResp.Turn != nil && startResp.Turn.ID != "" {
						turnID = startResp.Turn.ID
					} else if startResp.TurnID != "" {
						turnID = startResp.TurnID
					}
					if targetThread != "" && startResp.ThreadID != "" && startResp.ThreadID != targetThread {
						a.teardownTransport(tr)
						return worker.ExecResult{
							Status:  protocol.InputFailed,
							TurnID:  turnID,
							Message: fmt.Sprintf("%v: sol turn/start thread_id=%q != target %q", ErrSessionIDMismatch, startResp.ThreadID, targetThread),
						}, nil
					}
				}
			}
			continue
		}

		// 处理流式通知。
		switch msg.Method {
		case "item/agentMessage/delta", "codex/event/agent_message_delta", "turn/delta":
			var p struct {
				Delta string `json:"delta"`
				Text  string `json:"text"`
			}
			if json.Unmarshal(msg.Params, &p) == nil {
				d := p.Delta
				if d == "" {
					d = p.Text
				}
				if d != "" {
					answerBuf.WriteString(d)
					if req.OnDelta != nil {
						req.OnDelta(d)
					}
				}
			}

		case "item/started", "item/toolCall", "tool/event":
			var p struct {
				ToolName    string `json:"toolName"`
				ToolSummary string `json:"toolSummary"`
				Item        *struct {
					Type    string `json:"type"`
					Name    string `json:"name"`
					Command string `json:"command"`
					Summary string `json:"summary"`
				} `json:"item"`
			}
			if json.Unmarshal(msg.Params, &p) == nil {
				tName := strings.TrimSpace(p.ToolName)
				tSum := strings.TrimSpace(p.ToolSummary)
				if p.Item != nil {
					if tName == "" {
						tName = strings.TrimSpace(p.Item.Name)
					}
					if tName == "" && p.Item.Type != "" && p.Item.Type != "agentMessage" {
						tName = strings.TrimSpace(p.Item.Type)
					}
					if tSum == "" {
						tSum = strings.TrimSpace(p.Item.Summary)
					}
					if tSum == "" {
						tSum = strings.TrimSpace(p.Item.Command)
					}
				}
				if tName != "" && req.OnToolEvent != nil {
					req.OnToolEvent(tName, tSum)
				}
			}

		case "turn/completed", "turn/failed":
			var p struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
				Status   string `json:"status"`
				Answer   string `json:"answer"`
				Error    string `json:"error"`
				Turn     *struct {
					ID     string `json:"id"`
					Status string `json:"status"`
					Answer string `json:"answer"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(msg.Params, &p)

			if targetThread != "" && p.ThreadID != "" && p.ThreadID != targetThread {
				a.teardownTransport(tr)
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					TurnID:  turnID,
					Message: fmt.Sprintf("%v: sol turn/completed thread_id=%q != target %q", ErrSessionIDMismatch, p.ThreadID, targetThread),
				}, nil
			}
			if p.Turn != nil && p.Turn.ID != "" {
				turnID = p.Turn.ID
			} else if p.TurnID != "" {
				turnID = p.TurnID
			}

			statusStr := strings.ToLower(strings.TrimSpace(p.Status))
			if p.Turn != nil && p.Turn.Status != "" {
				statusStr = strings.ToLower(strings.TrimSpace(p.Turn.Status))
			}
			errText := strings.TrimSpace(p.Error)
			if errText == "" && p.Turn != nil && p.Turn.Error != nil {
				errText = strings.TrimSpace(p.Turn.Error.Message)
			}
			finalAnswer := p.Answer
			if finalAnswer == "" && p.Turn != nil {
				finalAnswer = p.Turn.Answer
			}
			if finalAnswer == "" {
				finalAnswer = answerBuf.String()
			}

			if msg.Method == "turn/failed" || statusStr == "failed" || statusStr == "error" {
				if errText == "" {
					errText = "sol turn failed"
				}
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					TurnID:  turnID,
					Answer:  finalAnswer,
					Message: errText,
				}, nil
			}
			if statusStr == "interrupted" || statusStr == "uncertain" {
				return worker.ExecResult{
					Status:  protocol.InputUncertain,
					TurnID:  turnID,
					Answer:  finalAnswer,
					Message: "sol turn interrupted before completion",
				}, errors.New("sol turn interrupted")
			}
			return worker.ExecResult{
				Status:  protocol.InputCompleted,
				TurnID:  turnID,
				Answer:  finalAnswer,
				Message: "ok",
			}, nil
		}
	}
}

// Stop 永久停写并关闭 Codex app-server 传输与子进程。
func (a *SolAdapter) Stop(ctx context.Context) error {
	a.mu.Lock()
	a.stopped = true
	tr := a.transport
	a.transport = nil
	a.mu.Unlock()

	if tr == nil {
		return nil
	}
	grace := a.cfg.ShutdownTimeout
	if d, ok := ctx.Deadline(); ok {
		if rem := time.Until(d); rem > 0 && rem < grace {
			grace = rem
		}
	}
	_ = tr.close(grace)
	return nil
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

func (a *SolAdapter) startStdioProcess() (solTransport, *worker.ExecResult, error) {
	cmdName := strings.TrimSpace(a.cfg.Command)
	if cmdName == "" {
		cmdName = "codex"
	}
	resolved, err := ResolveExecutable(cmdName, a.cfg.ResolveOpts)
	if err != nil {
		res := worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("resolve codex executable failed: %v", err),
		}
		return nil, &res, nil
	}

	args := make([]string, 0, len(a.cfg.PreArgs)+3)
	args = append(args, a.cfg.PreArgs...)
	args = append(args, "app-server", "--listen", "stdio://")

	procCtx, cancelProc := context.WithCancel(context.Background())
	cmd := buildCommand(procCtx, resolved, args, a.cfg.WorkDir, a.cfg.Env)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		cancelProc()
		return nil, nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		cancelProc()
		return nil, nil, err
	}
	stderrBuf := &boundedBuffer{limit: maxCapturedStderrBytes}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		cancelProc()
		return nil, nil, err
	}

	proc := &ndjsonProcess{
		cmd:        cmd,
		stdin:      stdinPipe,
		lines:      make(chan readLineResult, 64),
		waitDone:   make(chan error, 1),
		stderr:     stderrBuf,
		cancelProc: cancelProc,
	}

	go func() {
		defer close(proc.lines)
		reader := bufio.NewReaderSize(stdoutPipe, 64<<10)
		for {
			line, err := readNDJSONLine(reader, maxNDJSONLineBytes)
			if len(line) > 0 {
				proc.lines <- readLineResult{line: line}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					proc.lines <- readLineResult{err: err}
				}
				return
			}
		}
	}()
	go func() {
		proc.waitDone <- cmd.Wait()
		close(proc.waitDone)
	}()

	return &solStdioTransport{proc: proc}, nil, nil
}

func (a *SolAdapter) dialWS(ctx context.Context, endpoint string) (solTransport, error) {
	headers := make(http.Header)
	if tok := strings.TrimSpace(a.cfg.BearerToken); tok != "" {
		headers.Set("Authorization", "Bearer "+tok)
	}
	dialCtx, cancel := context.WithTimeout(ctx, a.cfg.StartupTimeout)
	defer cancel()
	conn, err := realtime.Dial(dialCtx, endpoint, headers)
	if err != nil {
		return nil, err
	}
	return &solWSTransport{conn: conn}, nil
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

type rpcCallError struct {
	code    int
	message string
}

func (e *rpcCallError) Error() string {
	return fmt.Sprintf("json-rpc error (%d): %s", e.code, e.message)
}

func (a *SolAdapter) sendRPCRequest(ctx context.Context, tr solTransport, id int64, method string, params any) error {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	return tr.writeMessage(ctx, raw)
}

func (a *SolAdapter) sendRPCNotification(ctx context.Context, tr solTransport, method string, params any) error {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	return tr.writeMessage(ctx, raw)
}

func (a *SolAdapter) awaitRPCResponse(ctx context.Context, tr solTransport, expectedID int64) (json.RawMessage, error) {
	for {
		raw, err := tr.readMessage(ctx)
		if err != nil {
			return nil, err
		}
		var msg jsonRPCMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if len(msg.ID) == 0 || !rpcIDMatches(msg.ID, expectedID) {
			continue
		}
		if msg.Error != nil {
			return nil, &rpcCallError{code: msg.Error.Code, message: msg.Error.Message}
		}
		return msg.Result, nil
	}
}

func rpcIDMatches(raw json.RawMessage, expected int64) bool {
	var num int64
	if err := json.Unmarshal(raw, &num); err == nil {
		return num == expected
	}
	return false
}
