package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
)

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
