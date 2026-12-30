package ledger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// GitSnapshot 为只读 Git 采集结果。
type GitSnapshot struct {
	Head          string
	Branch        string
	StatusSummary string
	DiffStat      string
}

// GitCollector 抽象只读 Git 采集，便于单测注入或使用真实临时 Git 仓库。
type GitCollector interface {
	Collect(ctx context.Context, workspaceRoot string) (GitSnapshot, error)
}

// ExecGitCollector 使用本机只读 git 命令采集仓库状态（GIT_OPTIONAL_LOCKS=0 + 超时保护）。
type ExecGitCollector struct {
	Timeout time.Duration
}

// Collect 依次只读采集 HEAD / Branch / status --short / diff --stat，单步超时均受限。
func (c *ExecGitCollector) Collect(ctx context.Context, workspaceRoot string) (GitSnapshot, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultGitTimeout
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return GitSnapshot{}, errors.New("workspace root is empty")
	}

	head, err := runGitReadOnly(ctx, timeout, workspaceRoot, "rev-parse", "HEAD")
	if err != nil {
		return GitSnapshot{}, err
	}
	branch, err := runGitReadOnly(ctx, timeout, workspaceRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitSnapshot{}, err
	}
	statusOut, err := runGitReadOnly(ctx, timeout, workspaceRoot, "status", "--short")
	if err != nil {
		return GitSnapshot{}, err
	}
	diffStat, err := runGitReadOnly(ctx, timeout, workspaceRoot, "diff", "--stat")
	if err != nil {
		return GitSnapshot{}, err
	}

	return GitSnapshot{
		Head:          strings.TrimSpace(head),
		Branch:        strings.TrimSpace(branch),
		StatusSummary: strings.TrimRight(statusOut, "\r\n"),
		DiffStat:      strings.TrimRight(diffStat, "\r\n"),
	}, nil
}

func runGitReadOnly(parent context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// 禁止 git status/diff 顺带刷新 .git/index 抢锁，保持严格只读。
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")

	var stdout limitedBuffer
	stdout.limit = maxGitOutputBytes
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s failed: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.buf.String(), nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	remaining := l.limit - l.buf.Len()
	if remaining <= 0 {
		return origLen, nil
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	_, _ = l.buf.Write(p)
	return origLen, nil
}
