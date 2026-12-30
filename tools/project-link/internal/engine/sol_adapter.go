package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/worker"
)

// SolAdapterConfig 配置 Codex (Sol) app-server JSON-RPC 适配器（支持 stdio 与 ws 传输）。
type SolAdapterConfig struct {
	Command         string // 默认 "codex"，经 ResolveExecutable 显式解析 .exe/.cmd（拒绝 .ps1）
	PreArgs         []string
	Env             []string
	WorkDir         string
	Model           string // 可选真实模型名；空值保持既有app-server默认行为。
	Endpoint        string // 可选 ws://127.0.0.1:<port> 端点；为空时默认使用 stdio:// 子进程模式
	BearerToken     string // 可选 ws 认证 Bearer Token
	StartupTimeout  time.Duration
	ShutdownTimeout time.Duration
	ResolveOpts     ResolveOptions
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
