package engine

import (
	"context"
	"errors"
	"fmt"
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
