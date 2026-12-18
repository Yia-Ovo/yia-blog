package lock

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestSingleWriterLockMutualExclusionAndRelease(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	h1, err := mgr.Acquire("yia-blog", "ws_0123456789abcdef01234567")
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	if _, err := mgr.Acquire("yia-blog", "ws_0123456789abcdef01234567"); !errors.Is(err, ErrLockHeld) {
		t.Fatalf("expected ErrLockHeld on second Acquire, got %v", err)
	}

	// 不同工作区互不阻塞。
	hOther, err := mgr.Acquire("yia-blog", "ws_fedcba9876543210fedcba98")
	if err != nil {
		t.Fatalf("different workspace Acquire failed: %v", err)
	}
	if err := hOther.Release(); err != nil {
		t.Fatalf("release other workspace: %v", err)
	}

	if err := h1.Release(); err != nil {
		t.Fatalf("release h1: %v", err)
	}
	// 幂等重复释放不报错。
	if err := h1.Release(); err != nil {
		t.Fatalf("idempotent second release h1: %v", err)
	}

	h2, err := mgr.Acquire("yia-blog", "ws_0123456789abcdef01234567")
	if err != nil {
		t.Fatalf("re-acquire after release failed: %v", err)
	}
	_ = h2.Release()
}

// TestSingleWriterLockReleasedByKernelOnSubprocessCrash 验证子进程持有 OS 独占锁后被强制 Kill，
// 操作系统内核立刻释放锁，父进程无任何残留 PID 死锁即可重新抢占。
func TestSingleWriterLockReleasedByKernelOnSubprocessCrash(t *testing.T) {
	stateDir := t.TempDir()
	const (
		projectID   = "yia-blog"
		workspaceID = "ws_crash0123456789abcdef01"
	)

	cmd := exec.Command(os.Args[0], "-test.run=^TestLockCrashHelperProcess$")
	cmd.Env = append(os.Environ(),
		"YIA_LOCK_HELPER=1",
		"YIA_LOCK_STATE_DIR="+stateDir,
		"YIA_LOCK_PROJECT="+projectID,
		"YIA_LOCK_WORKSPACE="+workspaceID,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	readyCh := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		if scanner.Scan() {
			readyCh <- strings.TrimSpace(scanner.Text())
		} else {
			readyCh <- ""
		}
	}()

	select {
	case line := <-readyCh:
		if line != "LOCKED" {
			t.Fatalf("helper failed to acquire lock, got %q", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for helper process to lock")
	}

	mgr, err := NewManager(stateDir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 子进程存活期间父进程必须被 OS 锁互斥拒绝。
	if _, err := mgr.Acquire(projectID, workspaceID); !errors.Is(err, ErrLockHeld) {
		t.Fatalf("expected ErrLockHeld while helper alive, got %v", err)
	}

	// 模拟进程崩溃：强杀子进程（不执行 Release）。
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill helper: %v", err)
	}
	_ = cmd.Wait()

	// 内核自动回收文件句柄后，父进程立刻成功抢占单写者锁。
	handle, err := mgr.Acquire(projectID, workspaceID)
	if err != nil {
		t.Fatalf("Acquire after subprocess crash failed (stale lock?): %v", err)
	}
	_ = handle.Release()
}

func TestLockCrashHelperProcess(t *testing.T) {
	if os.Getenv("YIA_LOCK_HELPER") != "1" {
		return
	}
	mgr, err := NewManager(os.Getenv("YIA_LOCK_STATE_DIR"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper NewManager: %v\n", err)
		os.Exit(2)
	}
	h, err := mgr.Acquire(os.Getenv("YIA_LOCK_PROJECT"), os.Getenv("YIA_LOCK_WORKSPACE"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper Acquire: %v\n", err)
		os.Exit(3)
	}
	// 故意保持句柄打开直到被父进程 Kill。
	_ = h
	fmt.Println("LOCKED")
	time.Sleep(30 * time.Second)
}
