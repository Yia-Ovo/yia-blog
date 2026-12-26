package engine

import (
	"context"
	"fmt"
	"strings"

	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/worker"
)

// FactoryOptions 配置真实引擎适配器的装配参数。
type FactoryOptions struct {
	Engine       string
	WorkDir      string
	Command      string // 可选覆盖默认 CLI 命令名（agy / claude / codex）
	AgyUseServer bool
	SolCommand   string // 可选覆盖热接力 Sol 时使用的 codex 命令名/路径（避免复用 cc/neon 的 Command）
	SolPreArgs   []string
	SolEnv       []string
	SolEndpoint  string // 可选 Codex app-server ws:// 端点
	SolToken     string
	SolModel     string // 非空时显式传给Sol，空值保留app-server既有默认。
}

// NewExecutor 按绑定引擎装配对应的真实 worker.EngineExecutor：
// - neon -> NDJSONRunner + AgyCodec
// - cc   -> NDJSONRunner + ClaudeCodec
// - sol  -> SolAdapter (Codex app-server)
func NewExecutor(opts FactoryOptions) (worker.EngineExecutor, error) {
	norm, err := protocol.NormalizeEngine(opts.Engine)
	if err != nil {
		return nil, err
	}
	switch norm {
	case protocol.EngineNeon:
		return NewNDJSONRunner(NDJSONRunnerConfig{
			Codec:   NewAgyCodec(opts.AgyUseServer),
			Command: strings.TrimSpace(opts.Command),
			WorkDir: opts.WorkDir,
		})
	case protocol.EngineCC:
		return NewNDJSONRunner(NDJSONRunnerConfig{
			Codec:   NewClaudeCodec(),
			Command: strings.TrimSpace(opts.Command),
			WorkDir: opts.WorkDir,
		})
	case protocol.EngineSol:
		solCmd := strings.TrimSpace(opts.SolCommand)
		if solCmd == "" {
			solCmd = strings.TrimSpace(opts.Command)
		}
		return NewSolAdapter(SolAdapterConfig{
			Command:     solCmd,
			PreArgs:     append([]string(nil), opts.SolPreArgs...),
			Env:         append([]string(nil), opts.SolEnv...),
			WorkDir:     opts.WorkDir,
			Model:       strings.TrimSpace(opts.SolModel),
			Endpoint:    strings.TrimSpace(opts.SolEndpoint),
			BearerToken: strings.TrimSpace(opts.SolToken),
		}), nil
	default:
		return nil, fmt.Errorf("unsupported engine %q", opts.Engine)
	}
}

// NewSolProvisioner 构造默认的 Sol 探活与会话准备器（SolProvisioner），供 daemon real 模式热接力使用：
// - 传入 targetSessionID 时调用 thread/resume 并严格校验返回 ID 一致；
// - targetSessionID 为空时调用 thread/start 获取新 thread_id；
// - 若建连/握手失败则立即清理子进程与连接，返回错误由 Worker 降级进入 waiting_sol。
func NewSolProvisioner(opts FactoryOptions) worker.SolFactory {
	return func(ctx context.Context, binding state.Binding, targetSessionID string) (worker.EngineExecutor, string, error) {
		workDir := strings.TrimSpace(opts.WorkDir)
		if workDir == "" {
			workDir = binding.LocalRoot
		}
		sol := NewSolAdapter(SolAdapterConfig{
			Command:     strings.TrimSpace(opts.SolCommand),
			PreArgs:     append([]string(nil), opts.SolPreArgs...),
			Env:         append([]string(nil), opts.SolEnv...),
			WorkDir:     workDir,
			Model:       strings.TrimSpace(opts.SolModel),
			Endpoint:    strings.TrimSpace(opts.SolEndpoint),
			BearerToken: strings.TrimSpace(opts.SolToken),
		})
		threadID, err := sol.PrepareSession(ctx, targetSessionID)
		if err != nil {
			_ = sol.Stop(context.Background())
			return nil, "", err
		}
		return sol, threadID, nil
	}
}
