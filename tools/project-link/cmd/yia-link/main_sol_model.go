package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"strings"
	"yia-link/internal/engine"
	"yia-link/internal/worker"
)

const defaultSolModel = "gpt-6.1-sol"

// bindDaemonSolModel 只设置本次daemon的模型，不修改用户全局Codex配置。
func bindDaemonSolModel(fs *flag.FlagSet) *string {
	model := strings.TrimSpace(os.Getenv("YIA_LINK_SOL_MODEL"))
	if model == "" {
		model = defaultSolModel
	}
	return fs.String("sol-model", model, "explicit Sol model (YIA_LINK_SOL_MODEL overrides the default)")
}

type stubExecutor struct{}

func (stubExecutor) Execute(_ context.Context, _ worker.ExecRequest) (worker.ExecResult, error) {
	return worker.ExecResult{}, errors.New("daemon running in stub engine mode (--engine-mode=stub)")
}

func (stubExecutor) Stop(context.Context) error { return nil }

// daemonStubSolProvisioner 允许单测在 --engine-mode=stub 下注入可控 SolProvisioner；默认 nil。
var daemonStubSolProvisioner worker.SolFactory

func buildDaemonSolProvisioner(mode string, opts engine.FactoryOptions, stubProvisioner worker.SolFactory) worker.SolFactory {
	if mode == "stub" {
		return stubProvisioner
	}
	return engine.NewSolProvisioner(opts)
}
