package engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/worker"
)

const (
	// Windows 下冷启动 claude/agy + SessionStart Hook（最长 10s）+ 插件初始化常超过 15s，留足握手余量。
	defaultStartupTimeout  = 45 * time.Second
	defaultShutdownTimeout = 2 * time.Second
	maxNDJSONLineBytes     = 4 << 20
	maxCapturedStderrBytes = 4096
)

var (
	// ErrResumeTargetNotFound 表示目标 --resume 会话不存在，必须快速失败（严禁静默新建副本）。
	ErrResumeTargetNotFound = errors.New("resume_target_not_found")
	// ErrSessionIDMismatch 表示子进程实际绑定的 session/conversation/thread ID 与目标不一致。
	ErrSessionIDMismatch = errors.New("engine session_id mismatch")
	// ErrExecutorStopped 表示执行器已停写，拒绝继续向子进程写入任何输入。
	ErrExecutorStopped = errors.New("engine executor stopped")
)

// StreamEventKind 归一化 agy / claude stream-json 单行输出事件类型。
type StreamEventKind string

const (
	StreamEventIgnore    StreamEventKind = "ignore"
	StreamEventInit      StreamEventKind = "init"
	StreamEventDelta     StreamEventKind = "delta"
	StreamEventToolEvent StreamEventKind = "tool_event"
	StreamEventResult    StreamEventKind = "result"
	StreamEventControl   StreamEventKind = "control"
	StreamEventFatal     StreamEventKind = "fatal" // 明确错误诊断，无 result 结帧证明。
)

// StreamEvent 是薄 StreamCodec 解码后的统一内部流事件。
type StreamEvent struct {
	Kind                 StreamEventKind
	SessionID            string
	TurnID               string
	Delta                string
	ToolName             string
	ToolSummary          string
	ResultStatus         string // protocol.InputCompleted | protocol.InputFailed | protocol.InputUncertain
	Answer               string
	ErrorMessage         string
	StartupFailureReason string
	ControlRequestID     string
	ControlOK            bool
}

// StreamCodec 将 agy / claude 的 CLI 参数、握手探活与 NDJSON 编解码差异收敛为薄接口。
type StreamCodec interface {
	Engine() string
	DefaultCommand() string
	BuildArgs(sessionID string) []string
	Handshake(ctx context.Context, proc *ndjsonProcess, targetSessionID string) (string, error)
	EncodeUserMessage(content string) ([]byte, error)
	DecodeLine(line []byte) (StreamEvent, error)
}

// NDJSONRunnerConfig 配置共享 NDJSON 子进程持续流执行器。
type NDJSONRunnerConfig struct {
	Codec           StreamCodec
	Command         string
	PreArgs         []string
	Env             []string
	WorkDir         string
	StartupTimeout  time.Duration
	ShutdownTimeout time.Duration
	ResolveOpts     ResolveOptions
}

type readLineResult struct {
	line []byte
	err  error
}

type boundedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	orig := len(p)
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		return orig, nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	_, _ = b.buf.Write(p)
	return orig, nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

type ndjsonProcess struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	lines      chan readLineResult
	waitDone   chan error
	stderr     *boundedBuffer
	fatal      chan error
	sessionID  string
	cancelProc context.CancelFunc
	writeMu    sync.Mutex
	closeOnce  sync.Once
	tree       processTree
	stopErr    error
}

func (p *ndjsonProcess) writeLine(payload []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	line := make([]byte, len(payload)+1)
	copy(line, payload)
	line[len(payload)] = '\n'
	_, err := p.stdin.Write(line)
	return err
}

func (p *ndjsonProcess) readLine(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-p.fatal:
		return nil, err
	case res, ok := <-p.lines:
		if !ok {
			return nil, io.EOF
		}
		return res.line, res.err
	}
}

// NDJSONRunner 承接 agy / claude 共享的子进程生命周期、单写者串行输入、NDJSON 读写、
// 流式回调 OnDelta/OnToolEvent、优雅停机及异常/超时转 uncertain 禁重放语义。
type NDJSONRunner struct {
	cfg NDJSONRunnerConfig

	execMu sync.Mutex // 严格串行化同一执行器的轮次写入与输出读取。

	procMu  sync.Mutex
	proc    *ndjsonProcess
	stopped bool
}

// NewNDJSONRunner 创建共享 NDJSON 子进程执行器。
func NewNDJSONRunner(cfg NDJSONRunnerConfig) (*NDJSONRunner, error) {
	if cfg.Codec == nil {
		return nil, errors.New("ndjson runner requires StreamCodec")
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = defaultStartupTimeout
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = defaultShutdownTimeout
	}
	return &NDJSONRunner{cfg: cfg}, nil
}

// Execute 实现 worker.EngineExecutor，串行执行单轮输入并实时回调 OnDelta / OnToolEvent。
func (r *NDJSONRunner) Execute(ctx context.Context, req worker.ExecRequest) (worker.ExecResult, error) {
	r.execMu.Lock()
	defer r.execMu.Unlock()

	r.procMu.Lock()
	if r.stopped {
		r.procMu.Unlock()
		return worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}, nil
	}
	r.procMu.Unlock()

	proc, fastFailRes, err := r.ensureProcess(ctx, strings.TrimSpace(req.NativeSessionID))
	if fastFailRes != nil {
		return *fastFailRes, nil
	}
	if err != nil {
		// 进程尚未写入任何用户输入即启动/握手失败，确知本轮未执行，归类为明确 failed 而非 uncertain，
		// 避免单次冷启动超时锁死整条双端互通会话。
		return worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("failed to start %s process: %v", r.cfg.Codec.Engine(), err),
		}, nil
	}

	userLine, err := r.cfg.Codec.EncodeUserMessage(req.Content)
	if err != nil {
		return worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("encode user message: %v", err),
		}, nil
	}

	// 二次确认 Stop() 未在建连窗口被调用，确保停写后绝不再向 stdin 写入字节。
	r.procMu.Lock()
	if r.stopped {
		r.procMu.Unlock()
		r.teardownProcess(proc)
		return worker.ExecResult{Status: protocol.InputCancelled, Message: ErrExecutorStopped.Error()}, nil
	}
	r.procMu.Unlock()

	select {
	case terminalErr := <-proc.fatal:
		// 握手成功与错误诊断同时到达时，先处理已知错误，尚未发送的用户输入不进入 uncertain。
		r.teardownProcess(proc)
		return worker.ExecResult{Status: protocol.InputFailed, Message: terminalErr.Error()}, nil
	default:
	}
	if err := proc.writeLine(userLine); err != nil {
		r.teardownProcess(proc)
		return worker.ExecResult{
			Status:  protocol.InputUncertain,
			Message: fmt.Sprintf("write user input to %s stdin failed: %v", r.cfg.Codec.Engine(), err),
		}, err
	}

	var answerBuf strings.Builder
	for {
		line, err := proc.readLine(ctx)
		if err != nil {
			stderrMsg := proc.stderr.String()
			r.teardownProcess(proc)
			msg := fmt.Sprintf("%s stream interrupted before result: %v", r.cfg.Codec.Engine(), err)
			if stderrMsg != "" && !errors.Is(err, ErrTerminalDiagnostic) {
				msg += " (" + stderrMsg + ")"
			}
			return worker.ExecResult{
				Status:  protocol.InputUncertain,
				Answer:  answerBuf.String(),
				Message: msg,
			}, err
		}

		ev, decErr := r.cfg.Codec.DecodeLine(line)
		if decErr != nil {
			// 单行非 JSON 诊断日志忽略，继续等待结帧（不误杀正常轮次）。
			continue
		}

		switch ev.Kind {
		case StreamEventFatal:
			// 已发送输入但缺少终态结帧，快速停进程并保持 uncertain，不能自动重放工具任务。
			r.teardownProcess(proc)
			terminalErr := fmt.Errorf("%w: %s", ErrTerminalDiagnostic, ev.ErrorMessage)
			return worker.ExecResult{Status: protocol.InputUncertain, Answer: answerBuf.String(), Message: terminalErr.Error()}, terminalErr
		case StreamEventInit:
			if req.NativeSessionID != "" && ev.SessionID != "" && ev.SessionID != req.NativeSessionID {
				r.teardownProcess(proc)
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					Message: fmt.Sprintf("%v: expected %q, got %q", ErrSessionIDMismatch, req.NativeSessionID, ev.SessionID),
				}, nil
			}
		case StreamEventDelta:
			if ev.Delta != "" {
				answerBuf.WriteString(ev.Delta)
				if req.OnDelta != nil {
					req.OnDelta(ev.Delta)
				}
			}
		case StreamEventToolEvent:
			if ev.ToolName != "" && req.OnToolEvent != nil {
				req.OnToolEvent(ev.ToolName, ev.ToolSummary)
			}
		case StreamEventResult:
			if ev.StartupFailureReason == "resume_target_not_found" {
				r.teardownProcess(proc)
				msg := ev.ErrorMessage
				if msg == "" {
					msg = "resume_target_not_found"
				}
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					TurnID:  ev.TurnID,
					Message: fmt.Sprintf("%v: %s", ErrResumeTargetNotFound, msg),
				}, nil
			}
			if req.NativeSessionID != "" && ev.SessionID != "" && ev.SessionID != req.NativeSessionID {
				r.teardownProcess(proc)
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					TurnID:  ev.TurnID,
					Message: fmt.Sprintf("%v: expected %q, got %q", ErrSessionIDMismatch, req.NativeSessionID, ev.SessionID),
				}, nil
			}
			if ev.ResultStatus == protocol.InputFailed {
				msg := ev.ErrorMessage
				if msg == "" {
					msg = "engine returned error result"
				}
				return worker.ExecResult{
					Status:  protocol.InputFailed,
					TurnID:  ev.TurnID,
					Answer:  ev.Answer,
					Message: msg,
				}, nil
			}
			finalAnswer := ev.Answer
			if finalAnswer == "" {
				finalAnswer = answerBuf.String()
			}
			return worker.ExecResult{
				Status:  protocol.InputCompleted,
				TurnID:  ev.TurnID,
				Answer:  finalAnswer,
				Message: "ok",
			}, nil
		}
	}
}

// Stop 永久停写并优雅停止活跃子进程（超时强杀），防止停写交接后原引擎继续写盘。
func (r *NDJSONRunner) Stop(ctx context.Context) error {
	r.procMu.Lock()
	r.stopped = true
	proc := r.proc
	r.proc = nil
	r.procMu.Unlock()

	if proc == nil {
		return nil
	}
	grace := r.cfg.ShutdownTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem > 0 && rem < grace {
			grace = rem
		}
	}
	return proc.stop(grace)
}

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

func readNDJSONLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := r.ReadLine()
		if len(chunk) > 0 {
			if buf.Len()+len(chunk) > maxBytes {
				return nil, fmt.Errorf("ndjson line exceeds %d bytes", maxBytes)
			}
			buf.Write(chunk)
		}
		if err != nil {
			if buf.Len() > 0 && errors.Is(err, io.EOF) {
				return bytes.TrimSpace(buf.Bytes()), nil
			}
			return nil, err
		}
		if !isPrefix {
			trimmed := bytes.TrimSpace(buf.Bytes())
			if len(trimmed) == 0 {
				buf.Reset()
				continue
			}
			return trimmed, nil
		}
	}
}
