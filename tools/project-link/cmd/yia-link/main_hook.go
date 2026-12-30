package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
	"yia-link/internal/approval"
	"yia-link/internal/cloudsync"
	"yia-link/internal/hook"
)

func runHook(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)

	var (
		engine       string
		eventName    string
		outerTimeout time.Duration
		innerTimeout time.Duration
	)
	fs.StringVar(&engine, "engine", "", "hook engine: agy | claude | codex")
	fs.StringVar(&eventName, "event", "", "optional fallback hook event name")
	fs.DurationVar(&outerTimeout, "outer-timeout", hook.DefaultOuterHookTimeout, "outer host hook timeout")
	fs.DurationVar(&innerTimeout, "inner-timeout", hook.DefaultInnerApprovalTimeout, "strict inner approval timeout (< outer-timeout)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	codec, err := hook.NewCodec(engine)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "hook error: %v\n", err)
		return 2
	}

	rawStdin, err := io.ReadAll(io.LimitReader(stdin, 2<<20))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "read hook stdin error: %v\n", err)
		return 1
	}

	_, store, _, ledgerMgr, devClient, err := buildDeps(cf)
	if err != nil {
		// 即使本地存储初始化失败，若为 PreToolUse 也必须 fail-closed 退出 0 输出 deny。
		if strings.EqualFold(strings.TrimSpace(eventName), hook.EventPreToolUse) {
			out, _ := codec.EncodePreToolDecision(hook.PreToolDecision{
				Decision: hook.DecisionDeny,
				Reason:   "yia-link hook local state init failed (fail-closed)",
			})
			_, _ = fmt.Fprintln(stdout, string(out))
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "hook init error: %v\n", err)
		return 1
	}

	handler := &hook.Handler{
		Store:                store,
		Ledger:               ledgerMgr,
		Client:               devClient,
		Policy:               &approval.RemoteApprovalPolicy{Store: store, StateDir: store.Dir()},
		OuterHookTimeout:     outerTimeout,
		InnerApprovalTimeout: innerTimeout,
	}
	res := handler.Handle(ctx, codec, rawStdin, eventName)
	if res.ExitCode == 0 && res.Event.EventName == hook.EventSessionStart && strings.TrimSpace(res.Event.CWD) != "" {
		if strings.TrimSpace(cf.server) != "" && strings.TrimSpace(cf.token) != "" {
			pullCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			_, _ = cloudsync.Pull(pullCtx, cf.server, cf.token, res.Event.CWD, nil)
			cancel()
		}
		if injected := cloudsync.BuildSessionStartContext(res.Event.CWD); injected != "" {
			if out, err := encodeSessionStartInjection(codec.EngineName(), injected); err == nil && len(out) > 0 {
				res.Stdout = out
			}
		}
	}
	if len(res.Stdout) > 0 {
		_, _ = fmt.Fprintln(stdout, string(res.Stdout))
	}
	return res.ExitCode
}

func encodeSessionStartInjection(engineName, text string) ([]byte, error) {
	if engineName == "agy" {
		return json.Marshal(map[string]any{
			"injectSteps": []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": text}},
			},
		})
	}
	return json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     hook.EventSessionStart,
			"additionalContext": text,
		},
	})
}
