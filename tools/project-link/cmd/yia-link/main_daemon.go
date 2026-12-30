package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
	"yia-link/internal/approval"
	"yia-link/internal/engine"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/terminal"
	"yia-link/internal/worker"
)

func runDaemon(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)
	solModel := bindDaemonSolModel(fs)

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
			SolModel:     *solModel,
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
		SolModel:    *solModel,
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
		InputReference:     daemonModelInputReference(cf),
		MemoryCommand:      daemonMemoryCommand(cf),
		StudyPrepare:       daemonStudyPrepare(cf),
		StudyTurn:          daemonStudyTurn(cf),
		StudyAbort:         daemonStudyAbort(cf),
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
