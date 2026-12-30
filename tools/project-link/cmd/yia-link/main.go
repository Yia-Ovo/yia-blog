package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/state"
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
	_, _ = fmt.Fprintln(w, "  chat       Shared cloud chat (--model sol|cc|neon), or --local daemon attachment")
	_, _ = fmt.Fprintln(w, "  daemon     Serial worker daemon (--engine-mode <real|stub>, WS tunnel + local IPC approval)")
}

type commonFlags struct {
	stateDir string
	server   string
	token    string
	projects string
	study    string
}

func bindCommonFlags(fs *flag.FlagSet, c *commonFlags) {
	fs.StringVar(&c.stateDir, "state-dir", os.Getenv("YIA_LINK_STATE_DIR"), "local state directory")
	fs.StringVar(&c.server, "server", os.Getenv("YIA_LINK_SERVER"), "blog-server base URL (optional)")
	fs.StringVar(&c.token, "token", os.Getenv("YIA_LINK_TOKEN"), "device Bearer token (optional)")
	// 运行时保留环境凭据，但 --help 不打印它作为默认参数。
	fs.Lookup("token").DefValue = ""
	fs.StringVar(&c.projects, "projects", os.Getenv("YIA_LINK_PROJECTS"), "comma-separated trusted project whitelist")
	fs.StringVar(&c.study, "study", os.Getenv("YIA_LINK_STUDY"), "explicit shared study topic (optional)")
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

func writeJSON(stdout, stderr io.Writer, v any) int {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "encode output json: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(raw))
	return 0
}
