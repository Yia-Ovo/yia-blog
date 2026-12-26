package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"yia-link/internal/cloudsync"
	"yia-link/internal/state"
)

// refreshLocalReference 的路径只取本机 binding，不接收网页提交的路径。
func refreshLocalReference(ctx context.Context, cf commonFlags, binding state.Binding) (cloudsync.InputReference, error) {
	if strings.TrimSpace(cf.server) == "" || strings.TrimSpace(cf.token) == "" {
		return cloudsync.InputReference{}, errors.New("本机未配置云端连接；沿用已有会话上下文")
	}
	pullCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, err := cloudsync.Pull(pullCtx, cf.server, cf.token, binding.LocalRoot, nil); err != nil {
		return cloudsync.InputReference{}, err
	}
	return cloudsync.ReadInputReference(binding.LocalRoot)
}

func daemonInputReference(cf commonFlags) func(context.Context, state.Binding) (string, string, error) {
	return func(ctx context.Context, binding state.Binding) (string, string, error) {
		reference, _, err := combinedInputReference(ctx, cf, binding)
		return reference.Text, reference.Digest, err
	}
}

func refreshChatReference(ctx context.Context, cf commonFlags, linkID string, stderr io.Writer) {
	store, err := state.NewStore(cf.stateDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "云端资料同步未完成，保留原会话：%v\n", err)
		return
	}
	local, err := store.Load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "云端资料同步未完成，保留原会话：%v\n", err)
		return
	}
	binding, ok := local.Bindings[linkID]
	if !ok || !binding.Enabled {
		_, _ = fmt.Fprintln(stderr, "云端资料同步未完成：未找到可信本机绑定，保留原会话。")
		return
	}
	_, hasLocal, refreshErr := combinedInputReference(ctx, cf, binding)
	if hasLocal {
		_, _ = fmt.Fprintln(stderr, "本机已核对的公考长期记忆可用；下一次输入将据此接续。")
	}
	if refreshErr != nil {
		_, _ = fmt.Fprintf(stderr, "接续资料同步未完成，保留原会话并继续连接（下次输入前会再次同步）：%v\n", refreshErr)
		return
	}
	_, _ = fmt.Fprintln(stderr, "接续资料已核验；下一次输入将参考可用学习记录、项目记忆和本机已核对历史。")
}
