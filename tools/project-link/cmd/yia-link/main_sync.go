package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"yia-link/internal/cloudsync"
)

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
