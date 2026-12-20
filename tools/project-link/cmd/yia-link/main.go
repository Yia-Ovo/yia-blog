package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"yia-link/internal/approval"
	"yia-link/internal/client"
	"yia-link/internal/cloudsync"
	"yia-link/internal/engine"
	"yia-link/internal/hook"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/mcp"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
	"yia-link/internal/terminal"
	"yia-link/internal/worker"
	"yia-link/internal/workspace"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "mcp":
		return runMCP(ctx, args[1:], stdin, stdout, stderr)
	case "cli":
		return runCLI(ctx, args[1:], stdout, stderr)
	case "hook":
		return runHook(ctx, args[1:], stdin, stdout, stderr)
	case "ledger":
		return runLedger(ctx, args[1:], stdout, stderr)
	case "sync-cloud":
		return runSyncCloud(ctx, args[1:], stdout, stderr)
	case "chat", "attach":
		return runChat(ctx, args[1:], stdin, stdout, stderr)
	case "daemon":
		return runDaemon(ctx, args[1:], stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown subcommand %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: yia-link <mcp|cli|hook|ledger|daemon> [flags]")
	_, _ = fmt.Fprintln(w, "  mcp     Run stdio JSON-RPC 2.0 MCP Server (stdout strictly protocol-only)")
	_, _ = fmt.Fprintln(w, "  cli     Offline/no-model control plane: enable | disable | status | handoff-sol")
	_, _ = fmt.Fprintln(w, "  hook    Lifecycle Hook entrypoint: --engine <agy|claude|codex> [--event <name>]")
	_, _ = fmt.Fprintln(w, "  ledger     Git-backed Session Ledger commands: snapshot | show")
	_, _ = fmt.Fprintln(w, "  sync-cloud Pull offline mobile cloud Q&A delta into .private/08-云端续聊同步/")
	_, _ = fmt.Fprintln(w, "  chat       Attach local terminal to running shared yia-link daemon (alias: attach)")
	_, _ = fmt.Fprintln(w, "  daemon     Serial worker daemon (--engine-mode <real|stub>, WS tunnel + local IPC approval)")
}

type commonFlags struct {
	stateDir string
	server   string
	token    string
	projects string
}

func bindCommonFlags(fs *flag.FlagSet, c *commonFlags) {
	fs.StringVar(&c.stateDir, "state-dir", os.Getenv("YIA_LINK_STATE_DIR"), "local state directory")
	fs.StringVar(&c.server, "server", os.Getenv("YIA_LINK_SERVER"), "blog-server base URL (optional)")
	fs.StringVar(&c.token, "token", os.Getenv("YIA_LINK_TOKEN"), "device Bearer token (optional)")
	fs.StringVar(&c.projects, "projects", os.Getenv("YIA_LINK_PROJECTS"), "comma-separated trusted project whitelist")
}

func buildDeps(c commonFlags) (*workspace.Registry, *state.Store, *lock.Manager, *ledger.Manager, client.DeviceClient, error) {
	var allowed []string
	if strings.TrimSpace(c.projects) != "" {
		for _, p := range strings.Split(c.projects, ",") {
			if p = strings.TrimSpace(p); p != "" {
				allowed = append(allowed, p)
			}
		}
	}
	reg := workspace.NewRegistry(allowed...)

	store, err := state.NewStore(c.stateDir)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	lockMgr, err := lock.NewManager(store.Dir())
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	ledgerMgr, err := ledger.NewManager(store.Dir(), nil)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	var devClient client.DeviceClient
	if strings.TrimSpace(c.server) != "" {
		devClient, err = client.NewHTTPClient(c.server, c.token, nil)
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
	}
	return reg, store, lockMgr, ledgerMgr, devClient, nil
}

func runMCP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	reg, store, lockMgr, ledgerMgr, devClient, err := buildDeps(cf)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mcp init error: %v\n", err)
		return 1
	}
	ctrl, err := worker.NewController(worker.ControllerConfig{
		Registry:    reg,
		Store:       store,
		LockManager: lockMgr,
		Ledger:      ledgerMgr,
		Client:      devClient,
		HoldLock:    true,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mcp controller error: %v\n", err)
		return 1
	}
	defer func() { _ = ctrl.Close() }()

	srv, err := mcp.NewServer(ctrl, stdin, stdout, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mcp server error: %v\n", err)
		return 1
	}
	if err := srv.Serve(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "mcp serve error: %v\n", err)
		return 1
	}
	return 0
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: yia-link cli <enable|disable|status|handoff-sol> [flags]")
		return 2
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("cli "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)

	var (
		linkID           string
		projectID        string
		workspacePath    string
		workspaceLabel   string
		engine           string
		sessionID        string
		historyAnchor    string
		allowSolFallback bool
		handoffID        string
		ledgerID         string
		solReady         bool
		toSessionID      string
	)
	switch sub {
	case "enable":
		fs.StringVar(&linkID, "link-id", "", "optional link_id")
		fs.StringVar(&projectID, "project", "", "trusted project_id")
		fs.StringVar(&workspacePath, "workspace", "", "local workspace root directory")
		fs.StringVar(&workspaceLabel, "label", "", "optional safe workspace label hint")
		fs.StringVar(&engine, "engine", "", "engine (sol|cc|neon|codex|claude|agy)")
		fs.StringVar(&sessionID, "session", "", "native session_id / conversation_id / thread_id")
		fs.StringVar(&historyAnchor, "anchor", "", "optional logical history anchor")
		fs.BoolVar(&allowSolFallback, "allow-sol-fallback", true, "allow manual handoff to Sol")
	case "disable", "status":
		fs.StringVar(&linkID, "link-id", "", "optional link_id")
		fs.StringVar(&workspacePath, "workspace", "", "optional workspace root directory")
	case "handoff-sol":
		fs.StringVar(&linkID, "link-id", "", "optional link_id")
		fs.StringVar(&workspacePath, "workspace", "", "optional workspace root directory")
		fs.StringVar(&handoffID, "handoff-id", "", "handoff_id to acknowledge")
		fs.StringVar(&ledgerID, "ledger-id", "", "optional pre-captured ledger_id")
		fs.BoolVar(&solReady, "sol-ready", false, "whether Sol target session is ready")
		fs.StringVar(&toSessionID, "to-session", "", "target Sol session/thread ID")
	default:
		_, _ = fmt.Fprintf(stderr, "unknown cli command %q\n", sub)
		return 2
	}

	if err := fs.Parse(rest); err != nil {
		return 2
	}

	reg, store, lockMgr, ledgerMgr, devClient, err := buildDeps(cf)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cli init error: %v\n", err)
		return 1
	}
	ctrl, err := worker.NewController(worker.ControllerConfig{
		Registry:    reg,
		Store:       store,
		LockManager: lockMgr,
		Ledger:      ledgerMgr,
		Client:      devClient,
		HoldLock:    false,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cli controller error: %v\n", err)
		return 1
	}
	defer func() { _ = ctrl.Close() }()

	var result any
	switch sub {
	case "enable":
		result, err = ctrl.Enable(ctx, worker.EnableInput{
			LinkID:           linkID,
			ProjectID:        projectID,
			WorkspacePath:    workspacePath,
			WorkspaceLabel:   workspaceLabel,
			Engine:           engine,
			NativeSessionID:  sessionID,
			AllowSolFallback: &allowSolFallback,
			HistoryAnchor:    historyAnchor,
		})
	case "disable":
		result, err = ctrl.Disable(ctx, worker.DisableInput{
			LinkID:        linkID,
			WorkspacePath: workspacePath,
		})
	case "status":
		result, err = ctrl.Status(ctx, worker.StatusInput{
			LinkID:        linkID,
			WorkspacePath: workspacePath,
		})
	case "handoff-sol":
		result, err = ctrl.HandoffSol(ctx, worker.HandoffSolInput{
			LinkID:        linkID,
			WorkspacePath: workspacePath,
			HandoffID:     handoffID,
			LedgerID:      ledgerID,
			SolReady:      solReady,
			ToSessionID:   toSessionID,
		})
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cli %s failed: %v\n", sub, err)
		return 1
	}
	return writeJSON(stdout, stderr, result)
}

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

func runSyncCloud(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sync-cloud", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)
	var workspacePath string
	fs.StringVar(&workspacePath, "workspace", "", "workspace root containing .private/")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(workspacePath) == "" {
		if wd, err := os.Getwd(); err == nil {
			workspacePath = wd
		}
	}
	res, err := cloudsync.Pull(ctx, cf.server, cf.token, workspacePath, nil)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "sync-cloud failed: %v\n", err)
		return 1
	}
	return writeJSON(stdout, stderr, res)
}

func runLedger(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: yia-link ledger <snapshot|show> [flags]")
		return 2
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("ledger "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)

	var (
		linkID        string
		workspacePath string
		engine        string
		sessionID     string
		switchEpoch   uint64
		anchor        string
		userDecision  string
	)
	fs.StringVar(&linkID, "link-id", "", "target link_id")
	if sub == "snapshot" {
		fs.StringVar(&workspacePath, "workspace", "", "workspace root (falls back to binding local_root)")
		fs.StringVar(&engine, "engine", "", "engine (falls back to binding engine)")
		fs.StringVar(&sessionID, "session", "", "native session_id (falls back to binding)")
		fs.Uint64Var(&switchEpoch, "epoch", 0, "switch_epoch (falls back to binding)")
		fs.StringVar(&anchor, "anchor", "", "logical transcript anchor (no local paths or .jsonl)")
		fs.StringVar(&userDecision, "decision", "", "optional literal user decision text")
	} else if sub != "show" {
		_, _ = fmt.Fprintf(stderr, "unknown ledger command %q\n", sub)
		return 2
	}

	if err := fs.Parse(rest); err != nil {
		return 2
	}
	_, store, _, ledgerMgr, devClient, err := buildDeps(cf)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ledger init error: %v\n", err)
		return 1
	}

	if sub == "show" {
		snap, err := ledgerMgr.Latest(linkID)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "ledger show failed: %v\n", err)
			return 1
		}
		if snap == nil {
			_, _ = fmt.Fprintln(stdout, "{}")
			return 0
		}
		return writeJSON(stdout, stderr, snap)
	}

	// snapshot
	st, err := store.Load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load state failed: %v\n", err)
		return 1
	}
	binding, hasBinding := st.Bindings[linkID]
	if workspacePath == "" && hasBinding {
		workspacePath = binding.LocalRoot
	}
	if engine == "" && hasBinding {
		engine = binding.Engine
	}
	if sessionID == "" && hasBinding {
		sessionID = binding.NativeSessionID
	}
	if switchEpoch == 0 {
		if hasBinding && binding.SwitchEpoch > 0 {
			switchEpoch = binding.SwitchEpoch
		} else {
			switchEpoch = 1
		}
	}

	var decisions []ledger.DecisionEntry
	if strings.TrimSpace(userDecision) != "" {
		decisions = append(decisions, ledger.DecisionEntry{
			Source: ledger.DecisionSourceUserLiteral,
			Text:   userDecision,
		})
	}

	snap, err := ledgerMgr.Capture(ctx, ledger.CaptureParams{
		LinkID:              linkID,
		Engine:              engine,
		NativeSessionID:     sessionID,
		SwitchEpoch:         switchEpoch,
		WorkspaceRoot:       workspacePath,
		LocalTranscriptPath: binding.LocalTranscriptPath,
		TranscriptAnchor:    anchor,
		Decisions:           decisions,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ledger snapshot failed: %v\n", err)
		return 1
	}

	if devClient != nil && hasBinding {
		if _, upErr := devClient.UploadLedger(ctx, protocol.LedgerViewToReq(binding.InstanceID, *snap)); upErr != nil {
			_, _ = fmt.Fprintf(stderr, "ledger upload warning: %v\n", upErr)
		}
	}
	return writeJSON(stdout, stderr, snap)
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

func runDaemon(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)

	var (
		linkID             string
		engineMode         string
		engineBin          string
		solBin             string
		agyServer          bool
		solEndpoint        string
		disableWS          bool
		disableIPC         bool
		pollInterval       time.Duration
		heartbeatInterval  time.Duration
		leaseRenewInterval time.Duration
		execTimeout        time.Duration
	)
	fs.StringVar(&linkID, "link-id", "", "active link_id to serve")
	fs.StringVar(&engineMode, "engine-mode", "real", "engine executor mode: real | stub")
	fs.StringVar(&engineBin, "engine-bin", "", "optional override executable name/path for real engine adapter")
	fs.StringVar(&solBin, "sol-bin", "", "optional override executable name/path for Sol hot-handoff adapter")
	fs.BoolVar(&agyServer, "agy-server", false, "pass --server instead of --no-server to agy")
	fs.StringVar(&solEndpoint, "sol-endpoint", "", "optional Codex app-server ws:// endpoint")
	fs.BoolVar(&disableWS, "disable-ws", false, "disable outbound WS tunnel and rely on polling fallback only")
	fs.BoolVar(&disableIPC, "disable-ipc", false, "disable local loopback IPC bridge for remote PreToolUse approval")
	fs.DurationVar(&pollInterval, "poll", 500*time.Millisecond, "claim poll interval")
	fs.DurationVar(&heartbeatInterval, "heartbeat", 15*time.Second, "heartbeat interval")
	fs.DurationVar(&leaseRenewInterval, "lease-renew", 5*time.Minute, "running -> running lease renewal interval")
	fs.DurationVar(&execTimeout, "exec-timeout", 15*time.Minute, "single input execution timeout")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(cf.server) == "" {
		_, _ = fmt.Fprintln(stderr, "daemon requires --server (or YIA_LINK_SERVER)")
		return 2
	}
	mode := strings.ToLower(strings.TrimSpace(engineMode))
	if mode != "real" && mode != "stub" {
		_, _ = fmt.Fprintf(stderr, "invalid --engine-mode %q (expected real|stub)\n", engineMode)
		return 2
	}

	_, store, lockMgr, ledgerMgr, devClient, err := buildDeps(cf)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "daemon init error: %v\n", err)
		return 1
	}
	st, err := store.Load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "daemon load state error: %v\n", err)
		return 1
	}
	binding, ok := st.Bindings[strings.TrimSpace(linkID)]
	if !ok || !binding.Enabled {
		_, _ = fmt.Fprintf(stderr, "daemon requires an enabled binding for link_id %q\n", linkID)
		return 1
	}

	var execAdapter worker.EngineExecutor
	if mode == "stub" {
		execAdapter = stubExecutor{}
	} else {
		execAdapter, err = engine.NewExecutor(engine.FactoryOptions{
			Engine:       binding.Engine,
			WorkDir:      binding.LocalRoot,
			Command:      engineBin,
			AgyUseServer: agyServer,
			SolCommand:   solBin,
			SolEndpoint:  solEndpoint,
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon create engine executor error: %v\n", err)
			return 1
		}
	}
	solProvisioner := buildDaemonSolProvisioner(mode, engine.FactoryOptions{
		Engine:      protocol.EngineSol,
		WorkDir:     binding.LocalRoot,
		SolCommand:  solBin,
		SolEndpoint: solEndpoint,
	}, daemonStubSolProvisioner)

	logf := func(format string, a ...any) {
		_, _ = fmt.Fprintf(stderr, "[yia-link/daemon] "+format+"\n", a...)
	}

	var activeWorker *worker.Worker
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if activeWorker != nil {
			_ = activeWorker.StopExecutor(stopCtx)
		} else {
			_ = execAdapter.Stop(stopCtx)
		}
		cancel()
	}()
	var tunnel *realtime.Tunnel
	if !disableWS {
		tunnel, err = realtime.NewTunnel(realtime.TunnelConfig{
			BaseURL: cf.server,
			Token:   cf.token,
			BindingProvider: func() realtime.BindingInfo {
				if activeWorker != nil {
					b, _, _ := activeWorker.Snapshot()
					return realtime.BindingInfo{
						LinkID:      b.LinkID,
						InstanceID:  b.InstanceID,
						SwitchEpoch: b.SwitchEpoch,
					}
				}
				return realtime.BindingInfo{
					LinkID:      binding.LinkID,
					InstanceID:  binding.InstanceID,
					SwitchEpoch: binding.SwitchEpoch,
				}
			},
			Logf: logf,
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon create ws tunnel error: %v\n", err)
			return 1
		}
	}

	var approvalBridge *approval.Bridge
	var termHub *terminal.Hub
	if !disableIPC {
		var sender approval.Sender
		if tunnel != nil {
			sender = tunnel
		}
		approvalBridge, err = approval.NewBridge(approval.BridgeConfig{
			StateDir: store.Dir(),
			Binding:  binding,
			Sender:   sender,
			RequestIDProvider: func() string {
				if activeWorker != nil {
					return activeWorker.CurrentRequestID()
				}
				return ""
			},
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon create approval ipc bridge error: %v\n", err)
			return 1
		}
		if err := approvalBridge.Start(); err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon start approval ipc bridge error: %v\n", err)
			return 1
		}
		defer func() { _ = approvalBridge.Close() }()

		termHub, err = terminal.NewHub(terminal.HubConfig{
			StateDir: store.Dir(),
			Binding:  binding,
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon create terminal hub error: %v\n", err)
			return 1
		}
		if err := termHub.Start(); err != nil {
			_, _ = fmt.Fprintf(stderr, "daemon start terminal hub error: %v\n", err)
			return 1
		}
		defer func() { _ = termHub.Close() }()
		logf("shared terminal hub listening on %s for link_id=%s", termHub.Address(), binding.LinkID)
	}

	w, err := worker.New(worker.Config{
		Binding:            binding,
		Client:             devClient,
		LockManager:        lockMgr,
		Store:              store,
		Ledger:             ledgerMgr,
		Executor:           execAdapter,
		SolProvisioner:     solProvisioner,
		Realtime:           tunnel,
		ApprovalBridge:     approvalBridge,
		TerminalHub:        termHub,
		PollInterval:       pollInterval,
		HeartbeatInterval:  heartbeatInterval,
		LeaseRenewInterval: leaseRenewInterval,
		ExecTimeout:        execTimeout,
		Logf:               logf,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "daemon create worker error: %v\n", err)
		return 1
	}
	activeWorker = w

	if err := w.Run(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "daemon run error: %v\n", err)
		return 1
	}
	return 0
}

func runChat(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		stateDir   string
		linkID     string
		sendText   string
		statusOnly bool
	)
	fs.StringVar(&stateDir, "state-dir", os.Getenv("YIA_LINK_STATE_DIR"), "local state directory")
	fs.StringVar(&linkID, "link-id", "", "optional active link_id (auto-discovers enabled binding when omitted)")
	fs.StringVar(&sendText, "send", "", "send a single message, stream its reply, and exit")
	fs.BoolVar(&statusOnly, "status", false, "print shared daemon status JSON and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	desc, err := terminal.DiscoverDescriptor(stateDir, linkID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "无法定位运行中的共享后台：%v\n提示：请确认本机 Yia Project Link 守护进程正在运行且已开启互通。\n", err)
		return 1
	}
	cli, err := terminal.NewClient(*desc)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "初始化本机终端客户端失败: %v\n", err)
		return 1
	}
	if statusOnly {
		snap, err := cli.Status(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "查询共享后台状态失败: %v\n", err)
			return 1
		}
		return writeJSON(stdout, stderr, snap)
	}
	if strings.TrimSpace(sendText) != "" {
		if err := cli.SendAndWait(ctx, sendText, stdout, stderr); err != nil {
			_, _ = fmt.Fprintf(stderr, "发送或接收回复失败: %v\n", err)
			return 1
		}
		return 0
	}
	if err := cli.RunInteractive(ctx, stdin, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "终端连接已断开: %v\n", err)
		return 1
	}
	return 0
}

func writeJSON(stdout, stderr io.Writer, v any) int {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "encode output json: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(raw))
	return 0
}
