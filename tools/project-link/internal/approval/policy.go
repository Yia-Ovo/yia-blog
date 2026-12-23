package approval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"yia-link/internal/hook"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
)

// RemoteApprovalPolicy 实现 hook.ApprovalPolicy：
// - 未开启双端互通（或未开启 SupportsRemoteApproval）的普通本地会话直接放行，不干扰日常使用；
// - 已开启双端互通的当前会话，经仅限回环 + 随机 secret 鉴权的本地 IPC 向 daemon 请求手机远程审批；
// - 铁律：daemon 离线、IPC 失败、WS 断连或内部超时一律 fail-closed 返回 DecisionDeny（配合 hook.Handler 主动 exit 0 输出 deny，绝不触发 agy fail-open）。
type RemoteApprovalPolicy struct {
	Store      *state.Store
	StateDir   string
	HTTPClient *http.Client
	Now        func() time.Time
}

func (p *RemoteApprovalPolicy) Evaluate(ctx context.Context, ev hook.Event) (hook.PreToolDecision, error) {
	if p == nil || p.Store == nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   "remote approval policy missing local state store (fail-closed)",
		}, nil
	}

	st, err := p.Store.Load()
	if err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   fmt.Sprintf("failed to load local state for approval (fail-closed): %v", err),
		}, nil
	}

	// 按精确会话身份查找已开启双端互通的绑定；普通未绑定本地会话直接放行。
	binding, ok := hook.FindActiveBinding(st, ev)
	if !ok || !binding.Enabled || !binding.Capabilities.SupportsRemoteApproval {
		return hook.PreToolDecision{Decision: hook.DecisionAllow}, nil
	}

	// 受控只读查询/联网工具与严格限定的学习笔记 Markdown 写路径直接放行，免卡 20 秒远程审批；
	// Shell 命令（Bash/PowerShell）及仓库源码/配置修改仍严格走手机远程审批 + fail-closed。
	if allowed, reason := autoAllowReason(binding, ev); allowed {
		return hook.PreToolDecision{Decision: hook.DecisionAllow, Reason: reason}, nil
	}

	stateDir := strings.TrimSpace(p.StateDir)
	if stateDir == "" {
		stateDir = p.Store.Dir()
	}

	desc, err := LoadDescriptor(stateDir, binding.LinkID)
	if err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   "yia-link daemon offline or local IPC unavailable (fail-closed)",
		}, nil
	}

	now := p.now()
	// 计算严格小于外层 hook timeout 的 expires_at（ctx 已由 hook.Handler 钳位至 EffectiveInnerTimeout < outer）。
	var expiresAt time.Time
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		rem := time.Until(deadline)
		if rem <= 0 {
			return hook.PreToolDecision{
				Decision: hook.DecisionDeny,
				Reason:   "approval inner timeout exhausted before dispatch (fail-closed)",
			}, nil
		}
		margin := rem / 10
		if margin > 500*time.Millisecond {
			margin = 500 * time.Millisecond
		}
		if margin < 10*time.Millisecond {
			margin = rem / 4
		}
		if rem-margin <= 0 {
			margin = 0
		}
		expiresAt = now.Add(rem - margin)
	} else {
		expiresAt = now.Add(hook.DefaultInnerApprovalTimeout)
	}
	maxExp := now.Add(realtime.MaxApprovalTTL - time.Second)
	if expiresAt.After(maxExp) {
		expiresAt = maxExp
	}

	reqBody := IPCRequest{
		LinkID:          binding.LinkID,
		Engine:          binding.Engine,
		NativeSessionID: binding.NativeSessionID,
		ToolName:        realtime.SanitizeToolName(ev.ToolName),
		ToolSummary:     realtime.FormatToolSummary(ev.ToolName, ev.ToolArgs),
		ExpiresAt:       expiresAt,
	}
	encoded, err := json.Marshal(reqBody)
	if err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   "failed to encode local IPC approval request (fail-closed)",
		}, nil
	}

	httpClient := p.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	endpoint := "http://" + desc.Address + ipcPathApproval
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   "failed to build local IPC request (fail-closed)",
		}, nil
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set(ipcHeaderSecret, desc.Secret)

	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   fmt.Sprintf("local IPC call to daemon failed (fail-closed): %v", err),
		}, nil
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxIPCBodyBytes))
	if err != nil || resp.StatusCode != http.StatusOK {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   fmt.Sprintf("daemon IPC returned HTTP %d (fail-closed)", resp.StatusCode),
		}, nil
	}

	var ipcResp IPCResponse
	if err := json.Unmarshal(rawResp, &ipcResp); err != nil {
		return hook.PreToolDecision{
			Decision: hook.DecisionDeny,
			Reason:   "invalid daemon IPC response JSON (fail-closed)",
		}, nil
	}

	if strings.EqualFold(strings.TrimSpace(ipcResp.Decision), realtime.DecisionAllow) {
		return hook.PreToolDecision{
			Decision: hook.DecisionAllow,
			Reason:   strings.TrimSpace(ipcResp.Reason),
		}, nil
	}

	reason := strings.TrimSpace(ipcResp.Reason)
	if reason == "" {
		reason = "denied by remote approval (fail-closed)"
	}
	return hook.PreToolDecision{
		Decision: hook.DecisionDeny,
		Reason:   reason,
	}, nil
}

func (p *RemoteApprovalPolicy) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

// allowedReadOnlyTools 列出明确无写盘/无命令执行副作用的只读与受控联网工具。
// 严禁将 Bash、PowerShell、exec_command、shell_command 等任意命令工具加入此表。
var allowedReadOnlyTools = map[string]bool{
	"read":                        true,
	"glob":                        true,
	"grep":                        true,
	"ls":                          true,
	"webfetch":                    true,
	"websearch":                   true,
	"notebookread":                true,
	"toolsearch":                  true,
	"read_file":                   true,
	"list_dir":                    true,
	"find_by_name":                true,
	"grep_search":                 true,
	"search_web":                  true,
	"mcp__yia-link__web_search":   true,
	"mcp__yia-link__web_fetch":    true,
	"mcp__yia-link__link_status":  true,
	"mcp_yia-link_web_search":     true,
	"mcp_yia-link_web_fetch":      true,
	"mcp_yia-link_link_status":    true,
}

// allowedNoteWriteSubdir 是免远程审批允许更新学习打卡与错题本 Markdown 的唯一受控子目录。
var allowedNoteWriteSubdir = filepath.Join(".private", "06-求职简历", "广西公安AI职位备考")

func autoAllowReason(binding state.Binding, ev hook.Event) (bool, string) {
	tool := strings.ToLower(strings.TrimSpace(ev.ToolName))
	if allowedReadOnlyTools[tool] {
		return true, "auto-allowed read-only or controlled web tool"
	}
	switch tool {
	case "edit", "write", "multiedit", "edit_file", "write_file":
		if isAllowedNoteWritePath(binding.LocalRoot, ev.ToolArgs) {
			return true, "auto-allowed markdown note write inside whitelisted study directory"
		}
	}
	return false, ""
}

func isAllowedNoteWritePath(localRoot string, rawArgs json.RawMessage) bool {
	root := strings.TrimSpace(localRoot)
	if root == "" || len(rawArgs) == 0 {
		return false
	}
	var args map[string]any
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return false
	}
	rawPath := ""
	for _, key := range []string{"file_path", "path", "Path", "target_file"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			rawPath = strings.TrimSpace(v)
			break
		}
	}
	if rawPath == "" {
		return false
	}
	if !strings.EqualFold(filepath.Ext(rawPath), ".md") {
		return false
	}

	canonicalRoot, err := resolvePathThroughAncestors(root)
	if err != nil {
		return false
	}
	allowedBase, err := resolvePathThroughAncestors(filepath.Join(canonicalRoot, allowedNoteWriteSubdir))
	if err != nil {
		return false
	}

	candidate := rawPath
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(canonicalRoot, candidate)
	}
	resolvedTarget, err := resolvePathThroughAncestors(candidate)
	if err != nil {
		return false
	}
	if !strings.EqualFold(filepath.Ext(resolvedTarget), ".md") {
		return false
	}
	return isStrictlyWithinDir(allowedBase, resolvedTarget)
}

// resolvePathThroughAncestors 将目标路径（即使文件尚未创建）沿已存在祖先目录解析符号链接，
// 防止通过目录或文件符号链接逃逸出白名单目录。
func resolvePathThroughAncestors(p string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	var tail []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
	}
}

func isStrictlyWithinDir(baseDir, target string) bool {
	cmpBase := filepath.Clean(baseDir)
	cmpTarget := filepath.Clean(target)
	if runtime.GOOS == "windows" {
		cmpBase = strings.ToLower(cmpBase)
		cmpTarget = strings.ToLower(cmpTarget)
	}
	rel, err := filepath.Rel(cmpBase, cmpTarget)
	if err != nil || rel == "" || rel == "." || rel == ".." {
		return false
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
