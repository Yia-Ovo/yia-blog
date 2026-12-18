package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrPowerShellScriptBlocked 表示拒绝在 Windows 上直接拉起 .ps1 脚本（避免被 PowerShell ExecutionPolicy 拦截）。
var ErrPowerShellScriptBlocked = errors.New("refusing to execute .ps1 script directly; resolve .exe, .cmd, or .bat instead")

// ResolveOptions 允许单测以确定性方式注入目标 GOOS 与 PATH 列表。
type ResolveOptions struct {
	GOOS     string
	PathEnv  string
	LookPath func(file string) (string, error)
}

// ResolveExecutable 显式解析可执行文件路径：
// - Windows 下严格按 .exe -> .cmd -> .bat 顺序解析，彻底绕过 npm 安装的 .ps1（防 ExecutionPolicy 拦截）；
// - 无论何平台，若显式指向 .ps1 或仅找到 .ps1，一律返回 ErrPowerShellScriptBlocked。
func ResolveExecutable(name string, opts ResolveOptions) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("executable name is empty")
	}

	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}

	lowerName := strings.ToLower(name)
	if strings.HasSuffix(lowerName, ".ps1") {
		return "", fmt.Errorf("%w: %s", ErrPowerShellScriptBlocked, name)
	}

	if goos != "windows" {
		if strings.ContainsAny(name, `/\`) {
			if isRegularFile(name) {
				abs, err := filepath.Abs(name)
				if err == nil {
					return abs, nil
				}
				return filepath.Clean(name), nil
			}
			return "", fmt.Errorf("executable %q not found", name)
		}
		look := opts.LookPath
		if look == nil {
			look = exec.LookPath
		}
		found, err := look(name)
		if err != nil {
			return "", err
		}
		if strings.HasSuffix(strings.ToLower(found), ".ps1") {
			return "", fmt.Errorf("%w: %s", ErrPowerShellScriptBlocked, found)
		}
		return found, nil
	}

	// Windows 解析：严格优先 .exe -> .cmd -> .bat，绝不拉起 .ps1。
	allowedExts := []string{".exe", ".cmd", ".bat"}
	hasAllowedExt := false
	for _, ext := range allowedExts {
		if strings.HasSuffix(lowerName, ext) {
			hasAllowedExt = true
			break
		}
	}

	// 1. 若入参含路径分隔符，直接按路径解析。
	if strings.ContainsAny(name, `/\`) {
		if hasAllowedExt {
			if isRegularFile(name) {
				return absClean(name), nil
			}
			return "", fmt.Errorf("executable %q not found", name)
		}
		for _, ext := range allowedExts {
			cand := name + ext
			if isRegularFile(cand) {
				return absClean(cand), nil
			}
		}
		if isRegularFile(name + ".ps1") {
			return "", fmt.Errorf("%w: %s", ErrPowerShellScriptBlocked, name+".ps1")
		}
		if isRegularFile(name) {
			return absClean(name), nil
		}
		return "", fmt.Errorf("executable %q not found (.exe/.cmd/.bat)", name)
	}

	// 2. 裸命令名：遍历 PATH 目录，每目录按 .exe -> .cmd -> .bat 顺序精确查找。
	pathEnv := opts.PathEnv
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	var dirs []string
	if runtime.GOOS == "windows" {
		dirs = filepath.SplitList(pathEnv)
	} else {
		dirs = strings.Split(pathEnv, ";")
	}

	sawPS1 := ""
	for _, dir := range dirs {
		dir = strings.TrimSpace(strings.Trim(dir, `"`))
		if dir == "" {
			continue
		}
		if hasAllowedExt {
			cand := filepath.Join(dir, name)
			if isRegularFile(cand) {
				return absClean(cand), nil
			}
			continue
		}
		for _, ext := range allowedExts {
			cand := filepath.Join(dir, name+ext)
			if isRegularFile(cand) {
				return absClean(cand), nil
			}
		}
		if sawPS1 == "" {
			ps1 := filepath.Join(dir, name+".ps1")
			if isRegularFile(ps1) {
				sawPS1 = ps1
			}
		}
	}

	if sawPS1 != "" {
		return "", fmt.Errorf("%w: only found %s", ErrPowerShellScriptBlocked, sawPS1)
	}
	return "", fmt.Errorf("executable %q not found in PATH (.exe/.cmd/.bat)", name)
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func absClean(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

// buildCommand 构造安全子进程命令（Windows .cmd/.bat 由 cmd.exe /d /c 或直接可执行文件拉起）。
func buildCommand(ctx context.Context, resolvedPath string, args []string, workDir string, extraEnv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, resolvedPath, args...)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd
}
