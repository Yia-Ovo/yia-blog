package engine

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// processTree keeps every tool child under the engine's stop boundary.
type processTree interface {
	terminate(time.Duration) error
	close() error
}

func (p *ndjsonProcess) stop(grace time.Duration) error {
	p.closeOnce.Do(func() {
		p.writeMu.Lock()
		_ = p.stdin.Close()
		p.writeMu.Unlock()

		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-p.waitDone:
		case <-timer.C:
		}
		if p.tree != nil {
			p.stopErr = p.tree.terminate(grace)
			p.stopErr = errors.Join(p.stopErr, p.tree.close())
		} else if p.cmd != nil && p.cmd.Process != nil {
			p.stopErr = errors.New("engine process tree was not registered; stop cannot be confirmed")
			_ = p.cmd.Process.Kill()
		}
		p.cancelProc()
		<-p.waitDone
	})
	return p.stopErr
}

// startManagedProcess 失败时释放启动上下文；成功后工具树随引擎统一停止。
func startManagedProcess(cmd *exec.Cmd, cancel context.CancelFunc) (processTree, error) {
	tree, err := startProcessTree(cmd)
	if err != nil {
		cancel()
	}
	return tree, err
}
