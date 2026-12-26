//go:build windows

package engine

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	jobKernel    = syscall.NewLazyDLL("kernel32.dll")
	jobCreate    = jobKernel.NewProc("CreateJobObjectW")
	jobSet       = jobKernel.NewProc("SetInformationJobObject")
	jobAssign    = jobKernel.NewProc("AssignProcessToJobObject")
	jobTerminate = jobKernel.NewProc("TerminateJobObject")
	jobQuery     = jobKernel.NewProc("QueryInformationJobObject")
	jobResume    = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeProcess")
)

type jobBasicLimits struct {
	ProcessUserTime, JobUserTime   int64
	Flags                          uint32
	MinWorkingSet, MaxWorkingSet   uintptr
	ActiveProcessLimit             uint32
	Affinity                       uintptr
	PriorityClass, SchedulingClass uint32
}

type jobExtendedLimits struct {
	Basic                                                      jobBasicLimits
	IO                                                         [6]uint64
	ProcessMemory, JobMemory, PeakProcessMemory, PeakJobMemory uintptr
}

type jobAccounting struct {
	Times                                                            [4]int64
	PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
}

type windowsProcessTree struct {
	mu     sync.Mutex
	handle syscall.Handle
}

// startProcessTree starts suspended, so the engine cannot spawn tools before Job assignment.
func startProcessTree(cmd *exec.Cmd) (processTree, error) {
	h, _, err := jobCreate.Call(0, 0)
	if h == 0 {
		return nil, fmt.Errorf("create engine job: %w", err)
	}
	tree := &windowsProcessTree{handle: syscall.Handle(h)}
	limits := jobExtendedLimits{}
	limits.Basic.Flags = 0x2000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE; no breakaway permission.
	if ok, _, err := jobSet.Call(h, 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		_ = tree.close()
		return nil, fmt.Errorf("configure engine job: %w", err)
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= 0x4 // CREATE_SUSPENDED
	ready := make(chan struct{})
	var readyOnce sync.Once
	unblockCancel := func() { readyOnce.Do(func() { close(ready) }) }
	defer unblockCancel()
	// CommandContext 的取消回调必须等纳管完成，不能先终止空 Job 再启动引擎。
	cmd.Cancel = func() error { <-ready; return tree.terminate(2 * time.Second) }
	if err := cmd.Start(); err != nil {
		_ = tree.close()
		return nil, err
	}
	process, err := syscall.OpenProcess(0x100|0x1|0x400|0x800, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		unblockCancel()
		_ = cmd.Wait()
		_ = tree.close()
		return nil, fmt.Errorf("open suspended engine: %w", err)
	}
	defer syscall.CloseHandle(process)
	if ok, _, err := jobAssign.Call(h, uintptr(process)); ok == 0 {
		_ = cmd.Process.Kill()
		unblockCancel()
		_ = cmd.Wait()
		_ = tree.close()
		return nil, fmt.Errorf("assign engine job: %w", err)
	}
	if status, _, _ := jobResume.Call(uintptr(process)); status != 0 {
		_ = tree.terminate(time.Second)
		unblockCancel()
		_ = cmd.Wait()
		_ = tree.close()
		return nil, fmt.Errorf("resume managed engine: NTSTATUS %#x", status)
	}
	return tree, nil
}

func (t *windowsProcessTree) terminate(timeout time.Duration) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.handle == 0 {
		return nil
	}
	if ok, _, err := jobTerminate.Call(uintptr(t.handle), 1); ok == 0 {
		return fmt.Errorf("terminate engine job: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for {
		var accounting jobAccounting
		if ok, _, err := jobQuery.Call(uintptr(t.handle), 1, uintptr(unsafe.Pointer(&accounting)), unsafe.Sizeof(accounting), 0); ok == 0 {
			return fmt.Errorf("verify engine job stopped: %w", err)
		}
		if accounting.ActiveProcesses == 0 {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("engine job still has %d active processes", accounting.ActiveProcesses)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (t *windowsProcessTree) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.handle == 0 {
		return nil
	}
	err := syscall.CloseHandle(t.handle)
	if err == nil {
		t.handle = 0
	}
	return err
}
