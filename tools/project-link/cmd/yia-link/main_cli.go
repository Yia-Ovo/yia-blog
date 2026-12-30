package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"yia-link/internal/worker"
)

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
