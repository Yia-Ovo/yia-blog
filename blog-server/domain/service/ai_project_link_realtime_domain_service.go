package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	projectLinkRealtimeToolName   = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,80}$`)
	projectLinkRealtimeDrivePath  = regexp.MustCompile(`[a-zA-Z]:[\\/]`)
	projectLinkRealtimeUnixPath   = regexp.MustCompile(`/(Users|home|root|etc|var|tmp|opt|mnt|proc|sys|dev|Library|Applications|System|private)/`)
	projectLinkRealtimeSecret     = regexp.MustCompile(`(?i)\b(?:sk-[a-zA-Z0-9_-]{8,}|eyJ[a-zA-Z0-9_-]{8,}\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+)`)
	projectLinkRealtimeBearer     = regexp.MustCompile(`(?i)\bbearer\s+(\S+)`)
	projectLinkRealtimeAssignment = regexp.MustCompile(`(?i)\b(?:api[_-]?key|password|passwd|secret|authorization|(?:access|refresh)[_-]?token|token)["']?\s*(:=|===|==|[:=])\s*`)
	projectLinkRealtimeCodeCall   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*(?:\(|\{)`)
)

func realtimeConflict(message string) error {
	return common.Errno{Code: 409, Msg: message}
}

func validRealtimeDelta(text string) bool {
	return validRealtimeContent(text, do.ProjectLinkRealtimeMaxDelta)
}

func isRealtimeRedactedValue(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) > 7 && strings.EqualFold(value[:6], "bearer") && unicode.IsSpace(rune(value[6])) {
		value = strings.TrimSpace(value[7:])
	}
	return strings.EqualFold(value, "[REDACTED]") || value == "[凭据已隐藏]"
}

// containsRealtimeCredential 区分已打印的凭据值与代码变量、空字符串和脱敏占位。
// Go 的 := 或环境读取表达式本身没有泄露凭据，不能因变量名切断实时会话。
func containsRealtimeCredential(text string) bool {
	if projectLinkRealtimeSecret.MatchString(text) {
		return true
	}
	for _, sub := range projectLinkRealtimeBearer.FindAllStringSubmatch(text, -1) {
		token := strings.TrimRight(sub[1], "\"'`,;})")
		if !isRealtimeRedactedValue(token) {
			return true
		}
	}
	for _, match := range projectLinkRealtimeAssignment.FindAllStringSubmatchIndex(text, -1) {
		value := strings.TrimSpace(text[match[1]:])
		if value == "" {
			continue
		}
		if value[0] == '"' || value[0] == '\'' || value[0] == '`' {
			quote := value[0]
			end := 1
			for end < len(value) {
				if value[end] == quote {
					break
				}
				if value[end] == '\\' && quote != '`' && end+1 < len(value) {
					end++
				}
				end++
			}
			literal := value[1:end]
			if literal == "" || isRealtimeRedactedValue(literal) {
				continue
			}
			return true
		}
		end := strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == ';' || r == '}' })
		if end < 0 {
			end = len(value)
		}
		literal := value[:end]
		if literal == "" || isRealtimeRedactedValue(literal) || strings.EqualFold(literal, "bearer") {
			continue
		}
		operator := text[match[2]:match[3]]
		if operator == ":=" || operator == "==" || operator == "===" || projectLinkRealtimeCodeCall.MatchString(literal) || literal == "nil" || literal == "null" {
			continue
		}
		// 普通 key=value 或 JSON/YAML 字段已给出非空值时，继续保守拒绝。
		return true
	}
	return false
}

func validRealtimeContent(text string, limit int) bool {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > limit || containsRealtimeCredential(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// validRealtimeSummary 拦截明确本机路径，允许代码路由与普通相对路径。
func validRealtimeSummary(text string, limit int) bool {
	return validRealtimeContent(text, limit) && !projectLinkRealtimeDrivePath.MatchString(text) && !projectLinkRealtimeUnixPath.MatchString(text) && !strings.Contains(text, `\\`) && !strings.Contains(text, "../") && !strings.Contains(text, "~/") && !strings.Contains(strings.ToLower(text), ".jsonl")
}

// ValidateRealtimeBinding 在任何入口核对当前活跃的 M1 绑定，不更新心跳、租约或旧桥接状态。
func (s *AIProjectLinkDomainService) ValidateRealtimeBinding(state *do.ProjectLinkState, access do.AIAccess, deviceID, linkID, instanceID string, epoch uint64) (do.ProjectLinkRealtimeBinding, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return do.ProjectLinkRealtimeBinding{}, err
	}
	if deviceID == "" || !isValidProjectLinkID(linkID) || !isValidProjectLinkID(instanceID) || epoch == 0 {
		return do.ProjectLinkRealtimeBinding{}, common.ParamErr
	}
	idx := findLinkIndex(state, linkID)
	if idx < 0 || !state.Links[idx].Enabled || state.Links[idx].AdminID != access.AdminID || state.Links[idx].DeviceID != deviceID {
		return do.ProjectLinkRealtimeBinding{}, common.PermissionErr
	}
	link := state.Links[idx]
	if link.SwitchEpoch != epoch || link.InstanceID != instanceID {
		return do.ProjectLinkRealtimeBinding{}, realtimeConflict("实时连接的执行版本或实例已失效。")
	}
	return do.ProjectLinkRealtimeBinding{AdminID: access.AdminID, LinkID: linkID, DeviceID: deviceID, InstanceID: instanceID, SwitchEpoch: epoch}, nil
}

// ValidateRealtimeEvent 限制设备上行事件种类、身份和公开文字预算；设备不能自行发出审批决议。
func (s *AIProjectLinkDomainService) ValidateRealtimeEvent(binding do.ProjectLinkRealtimeBinding, event do.ProjectLinkRealtimeEvent, now time.Time) error {
	if binding.AdminID == 0 || binding.DeviceID == "" || !isValidProjectLinkID(binding.LinkID) || !isValidProjectLinkID(binding.InstanceID) || binding.SwitchEpoch == 0 {
		return common.PermissionErr
	}
	if event.LinkID != binding.LinkID || event.SwitchEpoch != binding.SwitchEpoch {
		return realtimeConflict("实时事件的会话或执行版本已失效。")
	}
	if event.TS.IsZero() || event.TS.After(now.Add(do.ProjectLinkRealtimeApprovalTTL)) || event.TS.Before(now.Add(-do.ProjectLinkRealtimeApprovalTTL)) || event.Decision != "" || event.Stage != "" || event.HandoffID != "" || event.ToSessionID != "" {
		return common.ParamErr
	}
	if event.RequestID != "" && !isValidProjectLinkID(event.RequestID) {
		return common.ParamErr
	}
	if !validRealtimeDelta(event.Delta) || !validRealtimeSummary(event.ToolSummary, do.ProjectLinkRealtimeMaxSummary) || !validRealtimeSummary(event.Reason, do.ProjectLinkRealtimeMaxSummary) {
		return common.ParamErr.WithMsg("实时事件包含超长文字、路径或凭据。")
	}
	if event.ToolName != "" && !projectLinkRealtimeToolName.MatchString(event.ToolName) {
		return common.ParamErr
	}
	switch event.Type {
	case "stream_delta":
		if event.Delta == "" || event.ApprovalID != "" || !event.ExpiresAt.IsZero() {
			return common.ParamErr
		}
	case "tool_event":
		if event.ToolName == "" || event.ApprovalID != "" || !event.ExpiresAt.IsZero() {
			return common.ParamErr
		}
	case "approval_request":
		if !isValidProjectLinkID(event.ApprovalID) || !isValidProjectLinkID(event.RequestID) || event.ToolName == "" || strings.TrimSpace(event.ToolSummary) == "" || !event.ExpiresAt.After(now) || event.ExpiresAt.After(now.Add(do.ProjectLinkRealtimeApprovalTTL)) {
			return common.ParamErr
		}
	case "writer_state":
		if !isValidWriterState(event.WriterState) || event.ApprovalID != "" || !event.ExpiresAt.IsZero() {
			return common.ParamErr
		}
	case "ping":
		if event.ApprovalID != "" || !event.ExpiresAt.IsZero() {
			return common.ParamErr
		}
	default:
		return common.ParamErr.WithMsg("设备实时事件类型不受支持。")
	}
	return nil
}

// ValidateRealtimeRequest 防止实时输出或审批伪造请求关联；只有现行执行者的在途输入可以产生工具事件。
func (s *AIProjectLinkDomainService) ValidateRealtimeRequest(state *do.ProjectLinkState, access do.AIAccess, binding do.ProjectLinkRealtimeBinding, event do.ProjectLinkRealtimeEvent) error {
	current, err := s.ValidateRealtimeBinding(state, access, binding.DeviceID, binding.LinkID, binding.InstanceID, binding.SwitchEpoch)
	if err != nil {
		return err
	}
	if current != binding || event.LinkID != binding.LinkID || event.SwitchEpoch != binding.SwitchEpoch {
		return realtimeConflict("实时事件的会话或执行版本已失效。")
	}
	switch event.Type {
	case "stream_delta", "tool_event", "approval_request":
		if !isValidProjectLinkID(event.RequestID) {
			return common.ParamErr
		}
		if event.Type == "approval_request" && !state.Links[findLinkIndex(state, binding.LinkID)].Capabilities.SupportsRemoteApproval {
			return common.PermissionErr.WithMsg("当前执行器未启用远程工具审批能力。")
		}
		for _, input := range state.Inputs {
			if input.RequestID == event.RequestID && input.LinkID == binding.LinkID && input.AdminID == access.AdminID && input.SwitchEpoch == binding.SwitchEpoch && (input.Status == consts.AIProjectLinkInputClaimed || input.Status == consts.AIProjectLinkInputRunning) {
				return nil
			}
		}
		return realtimeConflict("实时事件对应的输入不存在、已结束或执行版本已变化。")
	case "ping", "writer_state":
		return nil
	default:
		return common.ParamErr
	}
}

func sameRealtimeBinding(left, right do.ProjectLinkRealtimeBinding) bool {
	return left == right
}

// PendingRealtimeApprovals 自动将到期或已换执行者的 pending 审批置为 expired，返回独立副本。
func (s *AIProjectLinkDomainService) PendingRealtimeApprovals(state *do.ProjectLinkRealtimeState, now time.Time) []do.ProjectLinkApproval {
	result := make([]do.ProjectLinkApproval, 0)
	if state == nil {
		return result
	}
	for i := range state.Approvals {
		approval := &state.Approvals[i]
		if approval.Status != do.ProjectLinkApprovalPending {
			continue
		}
		binding := state.Binding
		if !approval.ExpiresAt.After(now) || approval.AdminID != binding.AdminID || approval.LinkID != binding.LinkID || approval.SwitchEpoch != binding.SwitchEpoch || approval.InstanceID != binding.InstanceID || approval.DeviceID != binding.DeviceID {
			approval.Expire(now, "审批已过期或执行者已变化。")
			continue
		}
		result = append(result, *approval)
	}
	return result
}

// CreateRealtimeApproval 固定一次工具审批的身份、摘要和截止时间；相同编号不得改绑或延长有效期。
func (s *AIProjectLinkDomainService) CreateRealtimeApproval(state *do.ProjectLinkRealtimeState, binding do.ProjectLinkRealtimeBinding, event do.ProjectLinkRealtimeEvent, now time.Time) (*do.ProjectLinkApproval, error) {
	if state == nil || !sameRealtimeBinding(state.Binding, binding) {
		return nil, realtimeConflict("实时审批的执行者已变化。")
	}
	s.PendingRealtimeApprovals(state, now)
	if event.Type != "approval_request" {
		return nil, common.ParamErr
	}
	if err := s.ValidateRealtimeEvent(binding, event, now); err != nil {
		return nil, err
	}
	for i := range state.Approvals {
		approval := &state.Approvals[i]
		if approval.ApprovalID != event.ApprovalID {
			continue
		}
		if approval.AdminID != binding.AdminID || approval.LinkID != binding.LinkID || approval.DeviceID != binding.DeviceID || approval.InstanceID != binding.InstanceID || approval.SwitchEpoch != binding.SwitchEpoch || approval.RequestID != event.RequestID || approval.ToolName != event.ToolName || approval.ToolSummary != event.ToolSummary || !approval.ExpiresAt.Equal(event.ExpiresAt) {
			return nil, realtimeConflict("审批编号已绑定其他请求或内容。")
		}
		copy := *approval
		return &copy, nil
	}
	if len(state.Approvals) >= do.ProjectLinkRealtimeMaxApprovals {
		return nil, common.Errno{Code: 429, Msg: "实时审批数量已达上限，请等待旧记录清理。"}
	}
	approval := do.ProjectLinkApproval{ApprovalID: event.ApprovalID, RequestID: event.RequestID, LinkID: binding.LinkID, InstanceID: binding.InstanceID, DeviceID: binding.DeviceID, ToolName: event.ToolName, ToolSummary: event.ToolSummary, Status: do.ProjectLinkApprovalPending, AdminID: binding.AdminID, SwitchEpoch: binding.SwitchEpoch, CreatedAt: now, ExpiresAt: event.ExpiresAt}
	state.Approvals = append(state.Approvals, approval)
	return &approval, nil
}

// DecideRealtimeApproval 执行所有者的一次性 allow/deny 决策；过期或不同决议均 fail-closed 返回 409。
func (s *AIProjectLinkDomainService) DecideRealtimeApproval(state *do.ProjectLinkRealtimeState, access do.AIAccess, linkID, approvalID, decision, reason string, now time.Time) (*do.ProjectLinkApproval, error) {
	if s == nil || s.ai == nil || state == nil || state.Binding.AdminID != access.AdminID || state.Binding.LinkID != linkID {
		return nil, common.PermissionErr
	}
	if err := s.ai.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(linkID) || !isValidProjectLinkID(approvalID) || (decision != do.ProjectLinkApprovalAllow && decision != do.ProjectLinkApprovalDeny) || !validRealtimeSummary(reason, do.ProjectLinkRealtimeMaxSummary) {
		return nil, common.ParamErr
	}
	s.PendingRealtimeApprovals(state, now)
	for i := range state.Approvals {
		approval := &state.Approvals[i]
		if approval.ApprovalID != approvalID {
			continue
		}
		binding := state.Binding
		if approval.AdminID != access.AdminID || approval.LinkID != linkID || approval.DeviceID != binding.DeviceID || approval.InstanceID != binding.InstanceID || approval.SwitchEpoch != binding.SwitchEpoch {
			return nil, realtimeConflict("审批的会话或执行者已变化。")
		}
		if approval.Status == do.ProjectLinkApprovalResolved {
			if approval.Decision != decision {
				return nil, realtimeConflict("审批已作出其他决议。")
			}
			copy := *approval
			return &copy, nil
		}
		if approval.Status != do.ProjectLinkApprovalPending || !approval.ExpiresAt.After(now) {
			return nil, realtimeConflict("审批已过期，不能再批准。")
		}
		approval.Status, approval.Decision, approval.Reason, approval.ResolvedAt = do.ProjectLinkApprovalResolved, decision, reason, now
		copy := *approval
		return &copy, nil
	}
	return nil, realtimeConflict("审批单不存在或已清理。")
}

// DecideRealtimeApprovalForRequest 在提交新 allow 前，额外核对工具所属输入仍由现行执行者处理。
// 拒绝不会扩大工具权限，已决同决议重试保留原结果；失败不能提前把 pending 改成 allow。
func (s *AIProjectLinkDomainService) DecideRealtimeApprovalForRequest(m1 *do.ProjectLinkState, realtime *do.ProjectLinkRealtimeState, access do.AIAccess, linkID, approvalID, decision, reason string, now time.Time) (*do.ProjectLinkApproval, error) {
	if err := s.AuthorizeState(m1, access); err != nil {
		return nil, err
	}
	if realtime == nil {
		return nil, common.PermissionErr
	}
	current, err := s.ValidateRealtimeBinding(m1, access, realtime.Binding.DeviceID, linkID, realtime.Binding.InstanceID, realtime.Binding.SwitchEpoch)
	if err != nil {
		return nil, err
	}
	if current != realtime.Binding {
		return nil, realtimeConflict("审批的会话或执行者已变化。")
	}
	s.PendingRealtimeApprovals(realtime, now)
	wasPending := false
	for _, approval := range realtime.Approvals {
		if approval.ApprovalID == approvalID {
			wasPending = approval.Status == do.ProjectLinkApprovalPending
			break
		}
	}
	// 在独立副本上校验一次性决议，全部门禁通过后才提交。
	candidate := *realtime
	candidate.Approvals = append([]do.ProjectLinkApproval(nil), realtime.Approvals...)
	result, err := s.DecideRealtimeApproval(&candidate, access, linkID, approvalID, decision, reason, now)
	if err != nil {
		return nil, err
	}
	if wasPending && decision == do.ProjectLinkApprovalAllow {
		event := do.ProjectLinkRealtimeEvent{Type: "approval_request", LinkID: result.LinkID, SwitchEpoch: result.SwitchEpoch, RequestID: result.RequestID}
		if err := s.ValidateRealtimeRequest(m1, access, realtime.Binding, event); err != nil {
			return nil, err
		}
	}
	realtime.Approvals = candidate.Approvals
	return result, nil
}
