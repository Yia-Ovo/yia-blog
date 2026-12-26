//go:build !windows

package engine

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

type unixProcessTree struct{ pid int }

func startProcessTree(cmd *exec.Cmd) (processTree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return (&unixProcessTree{pid: cmd.Process.Pid}).terminate(2 * time.Second)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &unixProcessTree{pid: cmd.Process.Pid}, nil
}

func (t *unixProcessTree) terminate(timeout time.Duration) error {
	if err := syscall.Kill(-t.pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("terminate engine process group: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Kill(-t.pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("verify engine process group: %w", err)
		}
		if !time.Now().Before(deadline) {
			return errors.New("engine process group still has members")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (t *unixProcessTree) close() error { return nil }
