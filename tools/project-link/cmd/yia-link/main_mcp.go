package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"yia-link/internal/mcp"
	"yia-link/internal/worker"
)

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
