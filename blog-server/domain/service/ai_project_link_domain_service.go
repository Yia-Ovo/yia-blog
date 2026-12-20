package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"crypto/subtle"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	projectLinkIDPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	projectLinkWorkspacePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,64}$`)
	projectLinkSessionPattern   = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,128}$`)
	projectLinkHexSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	projectLinkDrivePrefix      = regexp.MustCompile(`(?i)(^|[^a-zA-Z0-9])[a-z]:[\\/]`)
)

// AIProjectLinkDomainService 承载项目双端互通与 Sol 接力的全部纯领域规则与状态机不变量。
// 本服务不访问 HTTP、Redis 或磁盘，所有外部入口与测试均须遵守同一套规则。
type AIProjectLinkDomainService struct {
	ai              *AIDomainService
	allowedProjects []string
}

// NewAIProjectLinkDomainService 创建项目双端互通领域服务；未指定白名单时默认仅允许 yia-blog / yia-project。
func NewAIProjectLinkDomainService(ai *AIDomainService, allowedProjects ...string) *AIProjectLinkDomainService {
	projects := slices.Clone(allowedProjects)
	if len(projects) == 0 {
		projects = []string{"yia-blog", "yia-project"}
	}
	return &AIProjectLinkDomainService{ai: ai, allowedProjects: projects}
}

// AuthorizeOwner 复核现行管理员启用状态、系统所有者身份与密码版本。
func (s *AIProjectLinkDomainService) AuthorizeOwner(ctx context.Context, adminID uint64) (do.AIAccess, uint64, error) {
	if s == nil || s.ai == nil {
		return do.AIAccess{}, 0, common.PermissionErr
	}
	return s.ai.BridgeAccess(ctx, adminID)
}

// AuthorizeState 校验状态文件严格归属当前资料所有者。
func (s *AIProjectLinkDomainService) AuthorizeState(state *do.ProjectLinkState, access do.AIAccess) error {
	if s == nil || s.ai == nil || state == nil || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	return s.ai.PrivateWorkspace(access)
}

// VerifyBridgeAttachments 校验待引用附件严格归属当前资料所有者且仍在有效期内。
// 本方法为纯领域规则，不触碰磁盘，由 App 层在只读回调中编排调用。
func (s *AIProjectLinkDomainService) VerifyBridgeAttachments(
	st *do.AIBridgeState,
	access do.AIAccess,
	attachmentIDs []string,
	now time.Time,
) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	if s == nil || s.ai == nil || st == nil {
		return common.PermissionErr
	}
	if err := s.ai.AuthorizeBridge(st, access); err != nil {
		return err
	}
	if len(attachmentIDs) > consts.AIProjectLinkAttachmentMaxCount {
		return common.ParamErr
	}
	seen := make(map[string]bool, len(attachmentIDs))
	for _, attID := range attachmentIDs {
		if !isValidProjectLinkID(attID) || seen[attID] {
			return common.ParamErr
		}
		seen[attID] = true
		matched := false
		for _, att := range st.Attachments {
			if att.ID == attID && att.AdminID == access.AdminID && att.ExpiresAt.After(now) {
				matched = true
				break
			}
		}
		if !matched {
			return common.PermissionErr.WithMsg("附件不存在、无权使用或已过期。")
		}
	}
	return nil
}

func projectLinkSecretEqual(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func containsLocalPathPattern(value string) bool {
	if value == "" {
		return false
	}
	if strings.Contains(value, "..") || strings.Contains(value, "\\") || strings.Contains(value, "/") || strings.Contains(value, ":\\") || strings.Contains(value, ":/") || strings.HasPrefix(value, "~") {
		return true
	}
	return projectLinkDrivePrefix.MatchString(value)
}

func isValidProjectLinkID(id string) bool {
	return projectLinkIDPattern.MatchString(id)
}

func isValidWorkspaceID(id string) bool {
	return projectLinkWorkspacePattern.MatchString(id) && !containsLocalPathPattern(id)
}

func isValidNativeSessionID(id string) bool {
	return projectLinkSessionPattern.MatchString(id) && !containsLocalPathPattern(id)
}

func isValidAnchor(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 {
		return false
	}
	if strings.Contains(value, "..") || strings.Contains(value, "/") || strings.Contains(value, "\\") || projectLinkDrivePrefix.MatchString(value) {
		return false
	}
	// 拒绝暴露本机绝对路径或原始文件名后缀。
	lower := strings.ToLower(value)
	if strings.Contains(lower, ".jsonl") || strings.HasPrefix(value, "~") {
		return false
	}
	return true
}

func isValidWorkspaceLabel(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 80 {
		return false
	}
	return !containsLocalPathPattern(label)
}

func isValidEngine(engine string) bool {
	switch engine {
	case consts.AIProjectLinkEngineSol, consts.AIProjectLinkEngineCC, consts.AIProjectLinkEngineNeon:
		return true
	default:
		return false
	}
}

func isValidProtocol(protocol string) bool {
	switch protocol {
	case consts.AIProjectLinkProtocolAppServer, consts.AIProjectLinkProtocolStreamJSON, consts.AIProjectLinkProtocolACP:
		return true
	default:
		return false
	}
}

func isValidWriterState(state string) bool {
	switch state {
	case consts.AIProjectLinkWriterIdle,
		consts.AIProjectLinkWriterRunning,
		consts.AIProjectLinkWriterStopping,
		consts.AIProjectLinkWriterHandedOff,
		consts.AIProjectLinkWriterUncertain,
		consts.AIProjectLinkWriterOffline:
		return true
	default:
		return false
	}
}

func isValidTriggerReason(reason string) bool {
	switch reason {
	case consts.AIProjectLinkTriggerEngineUnavailable,
		consts.AIProjectLinkTriggerExplicitFailure,
		consts.AIProjectLinkTriggerUserManual,
		consts.AIProjectLinkTriggerUncertainResolved:
		return true
	default:
		return false
	}
}

func (s *AIProjectLinkDomainService) isAllowedProject(projectID string) bool {
	if containsLocalPathPattern(projectID) {
		return false
	}
	return slices.Contains(s.allowedProjects, projectID)
}

func findLinkIndex(state *do.ProjectLinkState, linkID string) int {
	for i := range state.Links {
		if state.Links[i].LinkID == linkID {
			return i
		}
	}
	return -1
}

func findInputIndex(state *do.ProjectLinkState, linkID, requestID string) int {
	for i := range state.Inputs {
		if state.Inputs[i].LinkID == linkID && state.Inputs[i].RequestID == requestID {
			return i
		}
	}
	return -1
}

func findActiveHandoffIndex(state *do.ProjectLinkState, linkID string) int {
	for i := range state.Handoffs {
		h := &state.Handoffs[i]
		if h.LinkID != linkID {
			continue
		}
		if h.Stage == consts.AIProjectLinkHandoffRequested ||
			h.Stage == consts.AIProjectLinkHandoffAwaitingStopAck ||
			h.Stage == consts.AIProjectLinkHandoffStopConfirmed ||
			h.Stage == consts.AIProjectLinkHandoffWaitingSol {
			return i
		}
	}
	return -1
}

func firstUnreviewedUncertainInputID(state *do.ProjectLinkState, linkID string) string {
	for _, input := range state.Inputs {
		if input.LinkID == linkID && input.Status == consts.AIProjectLinkInputUncertain && input.ReviewedAt == nil {
			return input.RequestID
		}
	}
	return ""
}

// Expire 执行约束 A：claimed 或 running 状态一旦超过 LeaseUntil，立即转入 uncertain 并阻塞同 LinkID 后续任务；
// 严禁自动重置为 queued 重放，必须等待本机核对或所有者显式 review。
func (s *AIProjectLinkDomainService) Expire(state *do.ProjectLinkState, now time.Time) {
	if state == nil {
		return
	}
	for i := range state.Inputs {
		input := &state.Inputs[i]
		if input.Status != consts.AIProjectLinkInputClaimed && input.Status != consts.AIProjectLinkInputRunning {
			continue
		}
		if input.LeaseUntil.After(now) {
			continue
		}
		input.Status = consts.AIProjectLinkInputUncertain
		input.Lease = ""
		input.Message = "执行租约已超时，执行结果待核对；严禁自动重放，请先核对本地状态或由所有者确认。"
		input.UpdatedAt = now
		if idx := findLinkIndex(state, input.LinkID); idx >= 0 {
			link := &state.Links[idx]
			if input.SwitchEpoch == link.SwitchEpoch {
				link.WriterState = consts.AIProjectLinkWriterUncertain
				link.UpdatedAt = now
			}
		}
	}
}

// RegisterLink 显式开启或幂等重入一个已验证的本机项目会话绑定。
// 约束 C：同一 (AdminID, ProjectID, WorkspaceID) 下至多允许 1 个 Enabled==true 的活跃写者；
// 同 LinkID 同实例重入做幂等更新，不同 NativeSessionID 或不同 InstanceID 一律拒绝。
func (s *AIProjectLinkDomainService) RegisterLink(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID string,
	generatedLinkID string,
	params do.ProjectLinkRegisterParams,
	now time.Time,
) (*do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if deviceID == "" {
		return nil, common.PermissionErr
	}
	if !s.isAllowedProject(params.ProjectID) {
		return nil, common.PermissionErr.WithMsg("项目未在可信白名单中登记。")
	}
	params.WorkspaceLabel = strings.TrimSpace(params.WorkspaceLabel)
	params.HistoryAnchor = strings.TrimSpace(params.HistoryAnchor)
	if !isValidWorkspaceID(params.WorkspaceID) ||
		!isValidWorkspaceLabel(params.WorkspaceLabel) ||
		!isValidEngine(params.Engine) ||
		!isValidNativeSessionID(params.NativeSessionID) ||
		!isValidProjectLinkID(params.InstanceID) ||
		!isValidProtocol(params.Capabilities.Protocol) ||
		!isValidAnchor(params.HistoryAnchor) {
		return nil, common.ParamErr
	}
	targetLinkID := params.LinkID
	if targetLinkID != "" {
		if !isValidProjectLinkID(targetLinkID) {
			return nil, common.ParamErr
		}
	} else {
		if !isValidProjectLinkID(generatedLinkID) {
			return nil, common.ParamErr
		}
		targetLinkID = generatedLinkID
	}

	s.Expire(state, now)

	// 先处理指定 LinkID 已存在的场景：已关闭绑定保留历史，禁止重新激活；活跃绑定仅允许同实例幂等更新。
	if params.LinkID != "" {
		if idx := findLinkIndex(state, params.LinkID); idx >= 0 {
			existing := &state.Links[idx]
			if existing.AdminID != access.AdminID || existing.DeviceID != deviceID {
				return nil, common.PermissionErr
			}
			if !existing.Enabled {
				return nil, common.ParamErr.WithMsg("已关闭的绑定保留历史，不可重新开启，请新建绑定。")
			}
			if existing.ProjectID != params.ProjectID ||
				existing.WorkspaceID != params.WorkspaceID ||
				existing.Engine != params.Engine ||
				existing.NativeSessionID != params.NativeSessionID ||
				existing.InstanceID != params.InstanceID {
				return nil, common.PermissionErr.WithMsg("同一工作区已有活跃写者，禁止不同会话或不同实例覆盖。")
			}
			existing.WorkspaceLabel = params.WorkspaceLabel
			existing.Capabilities = params.Capabilities
			if params.HistoryAnchor != "" {
				existing.HistoryAnchor = params.HistoryAnchor
			}
			if params.AllowSolFallback != nil {
				existing.AllowSolFallback = *params.AllowSolFallback
			}
			existing.LastHeartbeatAt = now
			existing.UpdatedAt = now
			return existing, nil
		}
	}

	// 检查同 checkout (AdminID, ProjectID, WorkspaceID) 单写者互斥约束。
	for i := range state.Links {
		existing := &state.Links[i]
		if !existing.Enabled || existing.AdminID != access.AdminID {
			continue
		}
		if existing.ProjectID == params.ProjectID && existing.WorkspaceID == params.WorkspaceID {
			// 未显式传 LinkID 时，仅当所有精确身份完全一致（同设备、同实例、同引擎、同原生会话）允许幂等重入。
			if params.LinkID == "" &&
				existing.DeviceID == deviceID &&
				existing.InstanceID == params.InstanceID &&
				existing.Engine == params.Engine &&
				existing.NativeSessionID == params.NativeSessionID {
				existing.WorkspaceLabel = params.WorkspaceLabel
				existing.Capabilities = params.Capabilities
				if params.HistoryAnchor != "" {
					existing.HistoryAnchor = params.HistoryAnchor
				}
				if params.AllowSolFallback != nil {
					existing.AllowSolFallback = *params.AllowSolFallback
				}
				existing.LastHeartbeatAt = now
				existing.UpdatedAt = now
				return existing, nil
			}
			return nil, common.PermissionErr.WithMsg("同一工作区同一时刻仅允许一个活跃写者。")
		}
	}

	if len(state.Links) >= consts.AIProjectLinkMaxLinks {
		pruned := false
		for i, link := range state.Links {
			if !link.Enabled && firstUnreviewedUncertainInputID(state, link.LinkID) == "" {
				state.Links = append(state.Links[:i], state.Links[i+1:]...)
				pruned = true
				break
			}
		}
		if !pruned {
			return nil, common.ParamErr.WithMsg("项目互通绑定数量已达上限。")
		}
	}

	allowSolFallback := true
	if params.AllowSolFallback != nil {
		allowSolFallback = *params.AllowSolFallback
	}
	state.Links = append(state.Links, do.ProjectLink{
		LinkID:               targetLinkID,
		AdminID:              access.AdminID,
		ProjectID:            params.ProjectID,
		WorkspaceID:          params.WorkspaceID,
		WorkspaceLabel:       params.WorkspaceLabel,
		Engine:               params.Engine,
		NativeSessionID:      params.NativeSessionID,
		InstanceID:           params.InstanceID,
		DeviceID:             deviceID,
		Enabled:              true,
		SwitchEpoch:          1,
		LastAcceptedSequence: 0,
		WriterState:          consts.AIProjectLinkWriterIdle,
		AllowSolFallback:     allowSolFallback,
		Capabilities:         params.Capabilities,
		HistoryAnchor:        params.HistoryAnchor,
		CreatedAt:            now,
		UpdatedAt:            now,
		LastHeartbeatAt:      now,
	})
	return &state.Links[len(state.Links)-1], nil
}

// DisableLinkByAdmin 网页端显式关闭指定绑定；保留全部历史记录，阻止新手机输入。
func (s *AIProjectLinkDomainService) DisableLinkByAdmin(state *do.ProjectLinkState, access do.AIAccess, linkID string, now time.Time) (*do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(linkID) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)
	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	return disableLink(state, link, now), nil
}

// DeleteLinkByAdmin 网页/手机端清理已关闭的项目互通记录；活跃绑定与含未核对结果的绑定拒绝删除。
func (s *AIProjectLinkDomainService) DeleteLinkByAdmin(state *do.ProjectLinkState, access do.AIAccess, linkID string, now time.Time) error {
	if err := s.AuthorizeState(state, access); err != nil {
		return err
	}
	if !isValidProjectLinkID(linkID) {
		return common.ParamErr
	}
	s.Expire(state, now)
	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if link.Enabled {
		return common.ParamErr.WithMsg("请先关闭项目互通后再删除记录。")
	}
	if firstUnreviewedUncertainInputID(state, linkID) != "" {
		return common.ParamErr.WithMsg("存在未核对的执行结果，请先核对后再删除。")
	}
	state.Links = append(state.Links[:idx], state.Links[idx+1:]...)

	inputs := state.Inputs[:0]
	for _, item := range state.Inputs {
		if item.LinkID != linkID {
			inputs = append(inputs, item)
		}
	}
	state.Inputs = inputs

	handoffs := state.Handoffs[:0]
	for _, item := range state.Handoffs {
		if item.LinkID != linkID {
			handoffs = append(handoffs, item)
		}
	}
	state.Handoffs = handoffs

	ledgers := state.Ledgers[:0]
	for _, item := range state.Ledgers {
		if item.LinkID != linkID {
			ledgers = append(ledgers, item)
		}
	}
	state.Ledgers = ledgers
	return nil
}

// DisableLinkByDevice 本机 CLI/MCP 显式关闭指定绑定，须校验设备与控制端实例归属。
func (s *AIProjectLinkDomainService) DisableLinkByDevice(state *do.ProjectLinkState, access do.AIAccess, deviceID, linkID, instanceID string, now time.Time) (*do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if deviceID == "" || !isValidProjectLinkID(linkID) || !isValidProjectLinkID(instanceID) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)
	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != instanceID {
		return nil, common.PermissionErr
	}
	return disableLink(state, link, now), nil
}

func disableLink(state *do.ProjectLinkState, link *do.ProjectLink, now time.Time) *do.ProjectLink {
	if !link.Enabled {
		return link
	}
	disabledAt := now
	link.Enabled = false
	link.DisabledAt = &disabledAt
	link.UpdatedAt = now
	// 绑定关闭时中止尚未激活的接力，防止后续停写回执越过关闭态修改写者。
	if handoffIdx := findActiveHandoffIndex(state, link.LinkID); handoffIdx >= 0 {
		state.Handoffs[handoffIdx].Stage = consts.AIProjectLinkHandoffAborted
		state.Handoffs[handoffIdx].UpdatedAt = now
	}
	return link
}

// Heartbeat 上报本机在线心跳、能力与写者状态；过期 switch_epoch 或旧实例拒绝覆盖活跃写者。
func (s *AIProjectLinkDomainService) Heartbeat(state *do.ProjectLinkState, access do.AIAccess, deviceID string, params do.ProjectLinkHeartbeatParams, now time.Time) (*do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if deviceID == "" || !isValidProjectLinkID(params.LinkID) || !isValidProjectLinkID(params.InstanceID) || params.SwitchEpoch == 0 {
		return nil, common.ParamErr
	}
	if params.WriterState != "" && (!isValidWriterState(params.WriterState) || params.WriterState == consts.AIProjectLinkWriterHandedOff) {
		return nil, common.ParamErr
	}
	if params.Capabilities != nil && !isValidProtocol(params.Capabilities.Protocol) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)

	idx := findLinkIndex(state, params.LinkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != params.InstanceID {
		return nil, common.PermissionErr
	}
	if !link.Enabled {
		return nil, common.PermissionErr.WithMsg("该会话双端互通已关闭。")
	}
	if params.SwitchEpoch != link.SwitchEpoch {
		return nil, common.PermissionErr.WithMsg("switch_epoch 已过期，拒绝覆盖活跃写者状态。")
	}
	if params.Capabilities != nil {
		link.Capabilities = *params.Capabilities
	}
	// 存在未核对 uncertain 或进行中停写交接时，心跳不得洗白服务端阻塞态。
	hasUncertain := firstUnreviewedUncertainInputID(state, link.LinkID) != ""
	handoffIdx := findActiveHandoffIndex(state, link.LinkID)
	if hasUncertain {
		link.WriterState = consts.AIProjectLinkWriterUncertain
	} else if handoffIdx >= 0 {
		if state.Handoffs[handoffIdx].Stage == consts.AIProjectLinkHandoffWaitingSol {
			link.WriterState = consts.AIProjectLinkWriterOffline
		} else {
			link.WriterState = consts.AIProjectLinkWriterStopping
		}
	} else if params.WriterState != "" {
		link.WriterState = params.WriterState
	}
	link.LastHeartbeatAt = now
	link.UpdatedAt = now
	return link, nil
}

// SendMobileInput 手机网页端提交一条有序输入：
// 必须 enabled==true、同 request_id 幂等且异内容报错、存在未核对 uncertain 时阻塞入队。
func (s *AIProjectLinkDomainService) SendMobileInput(
	state *do.ProjectLinkState,
	access do.AIAccess,
	linkID, requestID, content string,
	attachmentIDs []string,
	now time.Time,
) (*do.ProjectLinkInput, bool, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, false, err
	}
	content = strings.TrimSpace(content)
	if !isValidProjectLinkID(linkID) || !isValidProjectLinkID(requestID) {
		return nil, false, common.ParamErr
	}
	if len(attachmentIDs) > consts.AIProjectLinkAttachmentMaxCount ||
		(content == "" && len(attachmentIDs) == 0) ||
		!utf8.ValidString(content) ||
		utf8.RuneCountInString(content) > consts.AIProjectLinkContentMaxRunes {
		return nil, false, common.ParamErr
	}
	seenAtt := make(map[string]bool, len(attachmentIDs))
	for _, attID := range attachmentIDs {
		if !isValidProjectLinkID(attID) || seenAtt[attID] {
			return nil, false, common.ParamErr
		}
		seenAtt[attID] = true
	}

	s.Expire(state, now)

	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return nil, false, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID {
		return nil, false, common.PermissionErr
	}

	// 同 LinkID + RequestID 幂等：内容一致返回原记录，内容或来源不一致直接报错。
	if existingIdx := findInputIndex(state, linkID, requestID); existingIdx >= 0 {
		existing := &state.Inputs[existingIdx]
		if existing.Source != consts.AIProjectLinkSourceMobile ||
			existing.Content != content ||
			!slices.Equal(existing.AttachmentIDs, attachmentIDs) {
			return nil, false, common.ParamErr.WithMsg("request_id 冲突：请求内容与原记录不一致。")
		}
		return existing, false, nil
	}

	if !link.Enabled {
		return nil, false, common.PermissionErr.WithMsg("双端互通已关闭，不再接收新输入。")
	}
	if firstUnreviewedUncertainInputID(state, link.LinkID) != "" {
		return nil, false, common.Errno{Code: 409, Msg: "存在结果待核对的 uncertain 输入，请先确认核对后再发送新指令。"}
	}
	if findActiveHandoffIndex(state, link.LinkID) >= 0 {
		return nil, false, common.Errno{Code: 409, Msg: "当前会话正在切换执行器，请等待接力完成。"}
	}

	pending := 0
	for _, input := range state.Inputs {
		if input.LinkID == link.LinkID &&
			(input.Status == consts.AIProjectLinkInputQueued ||
				input.Status == consts.AIProjectLinkInputClaimed ||
				input.Status == consts.AIProjectLinkInputRunning) {
			pending++
		}
	}
	if pending >= consts.AIProjectLinkMaxPendingPerLink {
		return nil, false, common.ParamErr.WithMsg("待处理输入队列已满，请等待电脑端执行完成。")
	}

	if err := ensureInputCapacity(state); err != nil {
		return nil, false, err
	}

	link.LastAcceptedSequence++
	link.UpdatedAt = now
	state.Inputs = append(state.Inputs, do.ProjectLinkInput{
		RequestID:       requestID,
		LinkID:          link.LinkID,
		AdminID:         access.AdminID,
		SwitchEpoch:     link.SwitchEpoch,
		Sequence:        link.LastAcceptedSequence,
		Source:          consts.AIProjectLinkSourceMobile,
		Engine:          link.Engine,
		NativeSessionID: link.NativeSessionID,
		Content:         content,
		AttachmentIDs:   slices.Clone(attachmentIDs),
		Status:          consts.AIProjectLinkInputQueued,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	return &state.Inputs[len(state.Inputs)-1], true, nil
}

// MirrorTerminalInput 将终端本地发起的用户输入与结果纳入同一 LastAcceptedSequence 全序与幂等键空间。
func (s *AIProjectLinkDomainService) MirrorTerminalInput(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID string,
	params do.ProjectLinkMirrorInputParams,
	now time.Time,
) (*do.ProjectLinkInput, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	params.Content = strings.TrimSpace(params.Content)
	if deviceID == "" ||
		!isValidProjectLinkID(params.LinkID) ||
		!isValidProjectLinkID(params.RequestID) ||
		!isValidProjectLinkID(params.InstanceID) ||
		params.SwitchEpoch == 0 ||
		params.Content == "" ||
		!utf8.ValidString(params.Content) ||
		utf8.RuneCountInString(params.Content) > consts.AIProjectLinkContentMaxRunes ||
		len(params.TurnID) > 128 ||
		!utf8.ValidString(params.Answer) ||
		utf8.RuneCountInString(params.Answer) > consts.AIProjectLinkAnswerMaxRunes ||
		!utf8.ValidString(params.Message) ||
		utf8.RuneCountInString(params.Message) > consts.AIProjectLinkMessageMaxRunes {
		return nil, common.ParamErr
	}
	status := params.Status
	if status == "" {
		status = consts.AIProjectLinkInputCompleted
	}
	switch status {
	case consts.AIProjectLinkInputRunning,
		consts.AIProjectLinkInputCompleted,
		consts.AIProjectLinkInputFailed,
		consts.AIProjectLinkInputUncertain,
		consts.AIProjectLinkInputCancelled:
	default:
		return nil, common.ParamErr
	}

	s.Expire(state, now)

	idx := findLinkIndex(state, params.LinkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != params.InstanceID {
		return nil, common.PermissionErr
	}
	if params.SwitchEpoch != link.SwitchEpoch {
		return nil, common.PermissionErr.WithMsg("switch_epoch 已过期，拒绝镜像旧写者输入。")
	}

	// 同 RequestID 幂等：同内容允许 running -> running 续租、running -> 终态推进或幂等重放，异内容报错。
	if existingIdx := findInputIndex(state, params.LinkID, params.RequestID); existingIdx >= 0 {
		existing := &state.Inputs[existingIdx]
		if existing.Source != consts.AIProjectLinkSourceTerminal || existing.Content != params.Content {
			return nil, common.ParamErr.WithMsg("request_id 冲突：终端镜像内容与原记录不一致。")
		}
		if existing.Status == consts.AIProjectLinkInputRunning {
			if existing.TurnID != "" && params.TurnID != "" && existing.TurnID != params.TurnID {
				return nil, common.ParamErr
			}
			if params.TurnID != "" {
				existing.TurnID = params.TurnID
			}
			if status == consts.AIProjectLinkInputRunning {
				existing.LeaseUntil = now.Add(consts.AIProjectLinkRunDuration)
				if params.Answer != "" {
					existing.Answer = params.Answer
				}
				if params.Message != "" {
					existing.Message = params.Message
				}
				existing.UpdatedAt = now
				link.LastHeartbeatAt = now
				link.UpdatedAt = now
				return existing, nil
			}
			existing.Status = status
			existing.LeaseUntil = time.Time{}
			existing.Answer = params.Answer
			existing.Message = params.Message
			existing.UpdatedAt = now
			if status == consts.AIProjectLinkInputUncertain {
				link.WriterState = consts.AIProjectLinkWriterUncertain
			} else if link.WriterState == consts.AIProjectLinkWriterRunning && firstUnreviewedUncertainInputID(state, link.LinkID) == "" && findActiveHandoffIndex(state, link.LinkID) < 0 {
				link.WriterState = consts.AIProjectLinkWriterIdle
			}
			link.LastHeartbeatAt = now
			link.UpdatedAt = now
		}
		return existing, nil
	}

	if !link.Enabled {
		return nil, common.PermissionErr.WithMsg("双端互通已关闭。")
	}
	if err := ensureInputCapacity(state); err != nil {
		return nil, err
	}

	link.LastAcceptedSequence++
	link.LastHeartbeatAt = now
	link.UpdatedAt = now
	var leaseUntil time.Time
	if status == consts.AIProjectLinkInputRunning {
		leaseUntil = now.Add(consts.AIProjectLinkRunDuration)
		if link.WriterState == consts.AIProjectLinkWriterIdle {
			link.WriterState = consts.AIProjectLinkWriterRunning
		}
	} else if status == consts.AIProjectLinkInputUncertain {
		link.WriterState = consts.AIProjectLinkWriterUncertain
	}
	state.Inputs = append(state.Inputs, do.ProjectLinkInput{
		RequestID:       params.RequestID,
		LinkID:          link.LinkID,
		AdminID:         access.AdminID,
		SwitchEpoch:     link.SwitchEpoch,
		Sequence:        link.LastAcceptedSequence,
		Source:          consts.AIProjectLinkSourceTerminal,
		Engine:          link.Engine,
		NativeSessionID: link.NativeSessionID,
		TurnID:          params.TurnID,
		Content:         params.Content,
		Status:          status,
		LeaseUntil:      leaseUntil,
		Answer:          params.Answer,
		Message:         params.Message,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	return &state.Inputs[len(state.Inputs)-1], nil
}

// ClaimInput 领取指定 LinkID 下条可执行的 queued 输入并签发租约。
// 严格遵守：enabled、switch_epoch 匹配、无未核对 uncertain、无进行中停写交接、同 LinkID 按 Sequence 严格串行。
func (s *AIProjectLinkDomainService) ClaimInput(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID string,
	params do.ProjectLinkClaimParams,
	lease string,
	now time.Time,
) (*do.ProjectLinkInput, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if deviceID == "" || !isValidProjectLinkID(params.LinkID) || !isValidProjectLinkID(params.InstanceID) || params.SwitchEpoch == 0 || lease == "" {
		return nil, common.ParamErr
	}

	s.Expire(state, now)

	idx := findLinkIndex(state, params.LinkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != params.InstanceID {
		return nil, common.PermissionErr
	}
	if !link.Enabled {
		return nil, common.PermissionErr.WithMsg("双端互通已关闭，禁止领取任务。")
	}
	if params.SwitchEpoch != link.SwitchEpoch {
		return nil, common.PermissionErr.WithMsg("switch_epoch 已过期，禁止领取任务。")
	}
	if firstUnreviewedUncertainInputID(state, link.LinkID) != "" {
		return nil, common.Errno{Code: 409, Msg: "存在未核对的 uncertain 输入，已阻塞领取后续任务。"}
	}
	if findActiveHandoffIndex(state, link.LinkID) >= 0 ||
		link.WriterState == consts.AIProjectLinkWriterStopping ||
		link.WriterState == consts.AIProjectLinkWriterHandedOff ||
		link.WriterState == consts.AIProjectLinkWriterUncertain ||
		link.WriterState == consts.AIProjectLinkWriterOffline {
		return nil, common.Errno{Code: 409, Msg: "当前写者状态不允许领取新任务。"}
	}

	// 按 Sequence 严格升序检查：同 LinkID 存在进行中的任务时不得越过前序领取下一条。
	indices := make([]int, 0)
	for i := range state.Inputs {
		if state.Inputs[i].LinkID == link.LinkID {
			indices = append(indices, i)
		}
	}
	sort.Slice(indices, func(a, b int) bool {
		return state.Inputs[indices[a]].Sequence < state.Inputs[indices[b]].Sequence
	})
	for _, i := range indices {
		input := &state.Inputs[i]
		if input.SwitchEpoch != link.SwitchEpoch {
			continue
		}
		if input.Status == consts.AIProjectLinkInputClaimed || input.Status == consts.AIProjectLinkInputRunning {
			return nil, nil
		}
	}
	for _, i := range indices {
		input := &state.Inputs[i]
		if input.SwitchEpoch != link.SwitchEpoch {
			continue
		}
		if input.Status == consts.AIProjectLinkInputQueued {
			input.Status = consts.AIProjectLinkInputClaimed
			input.Lease = lease
			input.LeaseUntil = now.Add(consts.AIProjectLinkClaimDuration)
			input.UpdatedAt = now
			link.LastHeartbeatAt = now
			link.UpdatedAt = now
			return input, nil
		}
	}
	return nil, nil
}

// ReportInput 上报输入执行阶段。
// Fencing Token 规则：若 switch_epoch < link.SwitchEpoch，迟到旧回执仅归档为 stale_archived，绝不修改当前写者状态。
func (s *AIProjectLinkDomainService) ReportInput(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID string,
	params do.ProjectLinkReportParams,
	now time.Time,
) (*do.ProjectLinkInput, bool, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, false, err
	}
	if deviceID == "" ||
		!isValidProjectLinkID(params.LinkID) ||
		!isValidProjectLinkID(params.RequestID) ||
		!isValidProjectLinkID(params.InstanceID) ||
		params.SwitchEpoch == 0 ||
		params.Lease == "" ||
		len(params.TurnID) > 128 ||
		!utf8.ValidString(params.Answer) ||
		utf8.RuneCountInString(params.Answer) > consts.AIProjectLinkAnswerMaxRunes ||
		!utf8.ValidString(params.Message) ||
		utf8.RuneCountInString(params.Message) > consts.AIProjectLinkMessageMaxRunes {
		return nil, false, common.ParamErr
	}
	switch params.Phase {
	case consts.AIProjectLinkInputRunning,
		consts.AIProjectLinkInputCompleted,
		consts.AIProjectLinkInputFailed,
		consts.AIProjectLinkInputUncertain,
		consts.AIProjectLinkInputCancelled:
	default:
		return nil, false, common.ParamErr
	}

	s.Expire(state, now)

	idx := findLinkIndex(state, params.LinkID)
	if idx < 0 {
		return nil, false, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID {
		return nil, false, common.PermissionErr
	}

	inputIdx := findInputIndex(state, params.LinkID, params.RequestID)
	if inputIdx < 0 {
		return nil, false, common.ParamErr.WithMsg("输入记录不存在。")
	}
	input := &state.Inputs[inputIdx]

	// 未来 epoch 或与输入所属 epoch 不一致的回执一律拒绝，防止旧 epoch 跨界触碰当前 epoch 输入。
	if params.SwitchEpoch > link.SwitchEpoch || params.SwitchEpoch != input.SwitchEpoch {
		return nil, false, common.PermissionErr
	}

	// Fencing Token 拦截：旧 epoch 的迟到回执仅允许归档未结（claimed/running 且租约匹配）输入；
	// 已完成/失败/取消的历史终态严禁篡改；已归档记录幂等返回且不覆盖原有 Answer/Message。
	if input.SwitchEpoch < link.SwitchEpoch {
		if input.Status == consts.AIProjectLinkInputStaleArchived {
			return input, true, nil
		}
		if input.Status == consts.AIProjectLinkInputCompleted ||
			input.Status == consts.AIProjectLinkInputFailed ||
			input.Status == consts.AIProjectLinkInputCancelled {
			return nil, false, common.Errno{Code: 409, Msg: "历史输入已处于终态，拒绝以旧 epoch 回执篡改。"}
		}
		if input.Status != consts.AIProjectLinkInputClaimed && input.Status != consts.AIProjectLinkInputRunning {
			return nil, false, common.Errno{Code: 409, Msg: "历史输入当前状态不允许归档为 stale_archived。"}
		}
		if !projectLinkSecretEqual(input.Lease, params.Lease) {
			return nil, false, common.PermissionErr.WithMsg("旧 epoch 任务租约无效。")
		}
		if input.TurnID != "" && params.TurnID != "" && input.TurnID != params.TurnID {
			return nil, false, common.ParamErr
		}
		if params.TurnID != "" {
			input.TurnID = params.TurnID
		}
		if params.Answer != "" {
			input.Answer = params.Answer
		}
		if params.Message != "" {
			input.Message = params.Message
		} else if input.Message == "" {
			input.Message = "迟到的旧 epoch 回执已归档，未改动当前写者状态。"
		}
		input.Status = consts.AIProjectLinkInputStaleArchived
		input.Lease = ""
		input.LeaseUntil = time.Time{}
		input.UpdatedAt = now
		return input, true, nil
	}

	// 当前 epoch 回执：严格校验实例、租约有效性与状态机流转。
	if link.InstanceID != params.InstanceID {
		return nil, false, common.PermissionErr
	}
	if !projectLinkSecretEqual(input.Lease, params.Lease) || !input.LeaseUntil.After(now) {
		return nil, false, common.PermissionErr.WithMsg("任务租约无效或已过期。")
	}
	if input.Status != consts.AIProjectLinkInputClaimed && input.Status != consts.AIProjectLinkInputRunning {
		return nil, false, common.ParamErr
	}
	if input.TurnID != "" && params.TurnID != "" && input.TurnID != params.TurnID {
		return nil, false, common.ParamErr
	}
	if params.TurnID != "" {
		input.TurnID = params.TurnID
	}

	switch params.Phase {
	case consts.AIProjectLinkInputRunning:
		// claimed -> running 与 running -> running 均刷新执行租约，支持长耗时任务续租。
		input.LeaseUntil = now.Add(consts.AIProjectLinkRunDuration)
		input.Status = consts.AIProjectLinkInputRunning
		if link.WriterState == consts.AIProjectLinkWriterIdle {
			link.WriterState = consts.AIProjectLinkWriterRunning
		}
	case consts.AIProjectLinkInputUncertain:
		input.Status = consts.AIProjectLinkInputUncertain
		input.Lease = ""
		input.LeaseUntil = time.Time{}
		link.WriterState = consts.AIProjectLinkWriterUncertain
	case consts.AIProjectLinkInputCompleted, consts.AIProjectLinkInputFailed, consts.AIProjectLinkInputCancelled:
		input.Status = params.Phase
		input.Lease = ""
		input.LeaseUntil = time.Time{}
		if link.WriterState == consts.AIProjectLinkWriterRunning && firstUnreviewedUncertainInputID(state, link.LinkID) == "" && findActiveHandoffIndex(state, link.LinkID) < 0 {
			link.WriterState = consts.AIProjectLinkWriterIdle
		}
	}

	input.Answer = params.Answer
	input.Message = params.Message
	input.UpdatedAt = now
	link.LastHeartbeatAt = now
	link.UpdatedAt = now
	return input, false, nil
}

// ReviewUncertainInput 所有者显式核对确认一条 uncertain 输入：
// 仅记录 ReviewedAt 并在无其他未核对项时解除写者阻塞，绝不改变状态或自动重放旧请求。
func (s *AIProjectLinkDomainService) ReviewUncertainInput(
	state *do.ProjectLinkState,
	access do.AIAccess,
	linkID, requestID string,
	now time.Time,
) (*do.ProjectLinkInput, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(linkID) || !isValidProjectLinkID(requestID) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)

	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	inputIdx := findInputIndex(state, linkID, requestID)
	if inputIdx < 0 {
		return nil, common.ParamErr.WithMsg("输入记录不存在。")
	}
	input := &state.Inputs[inputIdx]
	if input.Status != consts.AIProjectLinkInputUncertain {
		return nil, common.ParamErr.WithMsg("仅待核对（uncertain）状态的输入需要确认核对。")
	}
	if input.ReviewedAt != nil {
		return input, nil
	}
	reviewed := now
	input.ReviewedAt = &reviewed

	if firstUnreviewedUncertainInputID(state, link.LinkID) == "" && link.WriterState == consts.AIProjectLinkWriterUncertain {
		if handoffIdx := findActiveHandoffIndex(state, link.LinkID); handoffIdx >= 0 {
			if state.Handoffs[handoffIdx].Stage == consts.AIProjectLinkHandoffWaitingSol {
				link.WriterState = consts.AIProjectLinkWriterOffline
			} else {
				link.WriterState = consts.AIProjectLinkWriterStopping
			}
		} else {
			link.WriterState = consts.AIProjectLinkWriterIdle
		}
		link.UpdatedAt = now
	}
	return input, nil
}

// UploadLedger 上传增量 SessionLedger，校验单调 LedgerSeq、字节与条目预算及非路径锚点。
func (s *AIProjectLinkDomainService) UploadLedger(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID, instanceID string,
	ledger do.SessionLedger,
	now time.Time,
) (*do.SessionLedger, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if deviceID == "" ||
		!isValidProjectLinkID(ledger.LedgerID) ||
		!isValidProjectLinkID(ledger.LinkID) ||
		!isValidProjectLinkID(instanceID) ||
		!isValidEngine(ledger.Engine) ||
		!isValidNativeSessionID(ledger.NativeSessionID) ||
		ledger.SwitchEpoch == 0 ||
		ledger.LedgerSeq == 0 ||
		!isValidAnchor(ledger.TranscriptAnchor) {
		return nil, common.ParamErr
	}
	if len(ledger.GitHead) > 64 || len(ledger.GitBranch) > 128 ||
		!utf8.ValidString(ledger.GitHead) || !utf8.ValidString(ledger.GitBranch) ||
		!utf8.ValidString(ledger.GitStatusSummary) || len(ledger.GitStatusSummary) > 4096 ||
		!utf8.ValidString(ledger.GitDiffStat) || len(ledger.GitDiffStat) > 4096 {
		return nil, common.ParamErr
	}
	if len(ledger.VerifiedCommands) > consts.AIProjectLinkLedgerMaxCommands ||
		len(ledger.UserDecisions) > consts.AIProjectLinkLedgerMaxItems ||
		len(ledger.UnfinishedItems) > consts.AIProjectLinkLedgerMaxItems ||
		len(ledger.UncertainItems) > consts.AIProjectLinkLedgerMaxItems {
		return nil, common.ParamErr
	}
	for _, cmd := range ledger.VerifiedCommands {
		if strings.TrimSpace(cmd.Command) == "" || !utf8.ValidString(cmd.Command) || len(cmd.Command) > 512 ||
			!utf8.ValidString(cmd.Summary) || len(cmd.Summary) > 512 {
			return nil, common.ParamErr
		}
	}
	for _, list := range [][]string{ledger.UserDecisions, ledger.UnfinishedItems, ledger.UncertainItems} {
		for _, item := range list {
			if !utf8.ValidString(item) || len(item) > 512 {
				return nil, common.ParamErr
			}
		}
	}

	s.Expire(state, now)

	idx := findLinkIndex(state, ledger.LinkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != instanceID {
		return nil, common.PermissionErr
	}
	if ledger.SwitchEpoch != link.SwitchEpoch {
		return nil, common.PermissionErr.WithMsg("switch_epoch 已过期，拒绝写入旧 epoch 黑匣子。")
	}
	if ledger.CapturedAt.IsZero() {
		ledger.CapturedAt = now
	}

	computedDigest, err := do.SessionLedgerDigest(ledger)
	if err != nil {
		return nil, common.ParamErr
	}
	if ledger.ContentSHA256 == "" {
		ledger.ContentSHA256 = computedDigest
	} else if !projectLinkHexSHA256Pattern.MatchString(ledger.ContentSHA256) || !projectLinkSecretEqual(ledger.ContentSHA256, computedDigest) {
		return nil, common.ParamErr.WithMsg("SessionLedger content_sha256 与内容摘要不一致。")
	}

	raw, err := json.Marshal(ledger)
	if err != nil || len(raw) > consts.AIProjectLinkLedgerMaxBytes {
		return nil, common.ParamErr.WithMsg("SessionLedger 超过字节预算上限。")
	}

	// 幂等重放检查（同 LedgerID 且同序号与摘要）。
	for i := range state.Ledgers {
		existing := &state.Ledgers[i]
		if existing.LedgerID == ledger.LedgerID && existing.LinkID == ledger.LinkID {
			if existing.LedgerSeq == ledger.LedgerSeq && existing.ContentSHA256 == ledger.ContentSHA256 {
				return existing, nil
			}
			return nil, common.ParamErr.WithMsg("ledger_id 冲突：快照内容与原记录不一致。")
		}
	}
	if ledger.LedgerSeq <= link.LastLedgerSeq {
		return nil, common.ParamErr.WithMsg("ledger_seq 必须严格单调递增。")
	}

	if len(state.Ledgers) >= consts.AIProjectLinkMaxLedgers {
		pruneOldestUnreferencedLedger(state)
	}

	link.LastLedgerSeq = ledger.LedgerSeq
	link.LastHeartbeatAt = now
	link.UpdatedAt = now
	state.Ledgers = append(state.Ledgers, ledger)
	return &state.Ledgers[len(state.Ledgers)-1], nil
}

// RequestHandoffToSol 网页端发起向 Sol 的受控接力。
// 约束 B：无论原 WriterState 是否为 idle，均强制进入 awaiting_stop_ack，禁止服务端跳过本机停写确认。
func (s *AIProjectLinkDomainService) RequestHandoffToSol(
	state *do.ProjectLinkState,
	access do.AIAccess,
	handoffID string,
	params do.ProjectLinkHandoffRequestParams,
	now time.Time,
) (*do.ProjectLinkHandoff, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(handoffID) || !isValidProjectLinkID(params.LinkID) || !isValidTriggerReason(params.TriggerReason) {
		return nil, common.ParamErr
	}
	if params.TargetSolSessionID != "" && !isValidNativeSessionID(params.TargetSolSessionID) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)

	idx := findLinkIndex(state, params.LinkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[idx]
	if link.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	if !link.Enabled {
		return nil, common.PermissionErr.WithMsg("双端互通已关闭，无法发起接力。")
	}
	if !link.AllowSolFallback {
		return nil, common.PermissionErr.WithMsg("当前绑定未开启 Sol 接力策略。")
	}
	if link.Engine == consts.AIProjectLinkEngineSol {
		return nil, common.ParamErr.WithMsg("当前执行器已是 Sol，无需发起接力。")
	}
	if findActiveHandoffIndex(state, link.LinkID) >= 0 {
		return nil, common.Errno{Code: 409, Msg: "当前会话已有进行中的接力请求。"}
	}

	uncertainID := firstUnreviewedUncertainInputID(state, link.LinkID)
	if params.TriggerReason == consts.AIProjectLinkTriggerUncertainResolved && uncertainID != "" {
		return nil, common.Errno{Code: 409, Msg: "仍有未核对的 uncertain 输入，无法以 uncertain_resolved 发起接力。"}
	}

	if len(state.Handoffs) >= consts.AIProjectLinkMaxHandoffs {
		for i, h := range state.Handoffs {
			if h.Stage == consts.AIProjectLinkHandoffActivated || h.Stage == consts.AIProjectLinkHandoffAborted {
				state.Handoffs = append(state.Handoffs[:i], state.Handoffs[i+1:]...)
				break
			}
		}
	}

	link.WriterState = consts.AIProjectLinkWriterStopping
	link.UpdatedAt = now
	state.Handoffs = append(state.Handoffs, do.ProjectLinkHandoff{
		HandoffID:        handoffID,
		LinkID:           link.LinkID,
		AdminID:          access.AdminID,
		FromEpoch:        link.SwitchEpoch,
		ToEpoch:          link.SwitchEpoch + 1,
		FromEngine:       link.Engine,
		FromSessionID:    link.NativeSessionID,
		ToEngine:         consts.AIProjectLinkEngineSol,
		ToSessionID:      params.TargetSolSessionID,
		TriggerReason:    params.TriggerReason,
		Stage:            consts.AIProjectLinkHandoffAwaitingStopAck,
		UncertainInputID: uncertainID,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	return &state.Handoffs[len(state.Handoffs)-1], nil
}

// AckStopHandoff 本机确认原引擎停写释放锁，并按约束 B 支持两段式 Sol 激活：
// - sol_ready == false：记录 StopConfirmedAt，进入 waiting_sol、WriterState=offline，暂不推进 SwitchEpoch；
// - sol_ready == true + 合法 to_session_id：直接或从 waiting_sol 幂等激活（SwitchEpoch+1、Engine=sol、NativeSessionID=to_session_id）。
func (s *AIProjectLinkDomainService) AckStopHandoff(
	state *do.ProjectLinkState,
	access do.AIAccess,
	deviceID string,
	params do.ProjectLinkAckStopParams,
	now time.Time,
) (*do.ProjectLinkHandoff, *do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, nil, err
	}
	if deviceID == "" || !isValidProjectLinkID(params.HandoffID) || !isValidProjectLinkID(params.InstanceID) {
		return nil, nil, common.ParamErr
	}
	if params.LedgerID != "" && !isValidProjectLinkID(params.LedgerID) {
		return nil, nil, common.ParamErr
	}
	if params.ToSessionID != "" && !isValidNativeSessionID(params.ToSessionID) {
		return nil, nil, common.ParamErr
	}

	s.Expire(state, now)

	handoffIdx := -1
	for i := range state.Handoffs {
		if state.Handoffs[i].HandoffID == params.HandoffID {
			handoffIdx = i
			break
		}
	}
	if handoffIdx < 0 {
		return nil, nil, common.ParamErr.WithMsg("接力记录不存在。")
	}
	handoff := &state.Handoffs[handoffIdx]
	if handoff.AdminID != access.AdminID {
		return nil, nil, common.PermissionErr
	}

	linkIdx := findLinkIndex(state, handoff.LinkID)
	if linkIdx < 0 {
		return nil, nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := &state.Links[linkIdx]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != params.InstanceID {
		return nil, nil, common.PermissionErr
	}
	if !link.Enabled {
		return nil, nil, common.PermissionErr.WithMsg("双端互通已关闭，无法完成接力。")
	}

	// 已激活后的幂等重入校验。
	if handoff.Stage == consts.AIProjectLinkHandoffActivated {
		if params.SolReady &&
			handoff.StopConfirmedByInstanceID == params.InstanceID &&
			(params.ToSessionID == "" || params.ToSessionID == handoff.ToSessionID) &&
			(params.LedgerID == "" || params.LedgerID == handoff.LedgerID) {
			return handoff, link, nil
		}
		return nil, nil, common.Errno{Code: 409, Msg: "接力已激活，禁止以不同参数重复提交。"}
	}

	if handoff.Stage != consts.AIProjectLinkHandoffAwaitingStopAck && handoff.Stage != consts.AIProjectLinkHandoffWaitingSol {
		return nil, nil, common.ParamErr.WithMsg("当前接力阶段不允许停写确认。")
	}
	if link.SwitchEpoch != handoff.FromEpoch {
		return nil, nil, common.Errno{Code: 409, Msg: "switch_epoch 已变化，接力上下文已过期。"}
	}

	// 可选冻结本次接力使用的 SessionLedger 摘要。
	if params.LedgerID != "" {
		var foundLedger *do.SessionLedger
		for i := range state.Ledgers {
			if state.Ledgers[i].LedgerID == params.LedgerID && state.Ledgers[i].LinkID == link.LinkID {
				foundLedger = &state.Ledgers[i]
				break
			}
		}
		if foundLedger == nil {
			return nil, nil, common.ParamErr.WithMsg("指定的 SessionLedger 不存在。")
		}
		if handoff.LedgerID != "" && handoff.LedgerID != foundLedger.LedgerID {
			return nil, nil, common.ParamErr.WithMsg("接力已冻结其他 SessionLedger，禁止替换。")
		}
		handoff.LedgerID = foundLedger.LedgerID
		handoff.LedgerDigest = foundLedger.ContentSHA256
	}

	// 分支 1：原引擎已停写，但 Sol 暂不可用 -> 进入 waiting_sol，暂不推进 SwitchEpoch。
	if !params.SolReady {
		if handoff.StopConfirmedAt == nil {
			confirmed := now
			handoff.StopConfirmedAt = &confirmed
			handoff.StopConfirmedByInstanceID = params.InstanceID
		}
		handoff.Stage = consts.AIProjectLinkHandoffWaitingSol
		handoff.UpdatedAt = now
		link.WriterState = consts.AIProjectLinkWriterOffline
		link.LastHeartbeatAt = now
		link.UpdatedAt = now
		return handoff, link, nil
	}

	// 分支 2：sol_ready == true -> 校验未核对 uncertain 门禁与合法目标会话 ID，激活 Sol 并推进 SwitchEpoch。
	if handoff.UncertainInputID != "" {
		if idx := findInputIndex(state, link.LinkID, handoff.UncertainInputID); idx >= 0 {
			if state.Inputs[idx].Status == consts.AIProjectLinkInputUncertain && state.Inputs[idx].ReviewedAt == nil {
				return nil, nil, common.Errno{Code: 409, Msg: "存在未核对的 uncertain 输入，完成核对前禁止激活 Sol。"}
			}
		}
	}
	if firstUnreviewedUncertainInputID(state, link.LinkID) != "" {
		return nil, nil, common.Errno{Code: 409, Msg: "存在未核对的 uncertain 输入，完成核对前禁止激活 Sol。"}
	}

	targetSessionID := handoff.ToSessionID
	if params.ToSessionID != "" {
		if targetSessionID != "" && targetSessionID != params.ToSessionID {
			return nil, nil, common.ParamErr.WithMsg("目标 Sol 会话 ID 与发起接力时不一致。")
		}
		targetSessionID = params.ToSessionID
	}
	if !isValidNativeSessionID(targetSessionID) {
		return nil, nil, common.ParamErr.WithMsg("激活 Sol 时必须提供合法的目标会话 ID。")
	}

	if handoff.StopConfirmedAt == nil {
		confirmed := now
		handoff.StopConfirmedAt = &confirmed
		handoff.StopConfirmedByInstanceID = params.InstanceID
	}
	handoff.ToSessionID = targetSessionID
	handoff.ToEpoch = handoff.FromEpoch + 1
	handoff.Stage = consts.AIProjectLinkHandoffActivated
	handoff.UpdatedAt = now

	link.SwitchEpoch = handoff.ToEpoch
	link.Engine = consts.AIProjectLinkEngineSol
	link.NativeSessionID = targetSessionID
	link.WriterState = consts.AIProjectLinkWriterIdle
	link.LastHeartbeatAt = now
	link.UpdatedAt = now

	// 取消旧 epoch 尚未开始执行的 queued 输入，避免阻塞新 epoch 串行队列；
	// 已开始（claimed/running）的旧输入保留以便迟到回执触发 stale_archived。
	for i := range state.Inputs {
		input := &state.Inputs[i]
		if input.LinkID == link.LinkID && input.SwitchEpoch < link.SwitchEpoch && input.Status == consts.AIProjectLinkInputQueued {
			input.Status = consts.AIProjectLinkInputCancelled
			input.Message = "执行器已切换至 Sol，旧队列未执行输入已取消。"
			input.UpdatedAt = now
		}
	}

	return handoff, link, nil
}

// ListLinks 查询当前所有者的全部项目互通绑定，先触发租约过期核对。
func (s *AIProjectLinkDomainService) ListLinks(state *do.ProjectLinkState, access do.AIAccess, now time.Time) ([]do.ProjectLink, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	s.Expire(state, now)
	result := make([]do.ProjectLink, 0, len(state.Links))
	for _, link := range state.Links {
		if link.AdminID == access.AdminID {
			result = append(result, link)
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result, nil
}

// GetLinkDetail 查询单个绑定的有序输入队列、接力历史与最新 SessionLedger。
func (s *AIProjectLinkDomainService) GetLinkDetail(state *do.ProjectLinkState, access do.AIAccess, linkID string, now time.Time) (*do.ProjectLinkDetail, error) {
	if err := s.AuthorizeState(state, access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(linkID) {
		return nil, common.ParamErr
	}
	s.Expire(state, now)

	idx := findLinkIndex(state, linkID)
	if idx < 0 {
		return nil, common.ParamErr.WithMsg("项目互通绑定不存在。")
	}
	link := state.Links[idx]
	if link.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}

	inputs := make([]do.ProjectLinkInput, 0)
	for _, input := range state.Inputs {
		if input.LinkID == linkID && input.AdminID == access.AdminID {
			copied := input
			copied.AttachmentIDs = slices.Clone(input.AttachmentIDs)
			inputs = append(inputs, copied)
		}
	}
	sort.SliceStable(inputs, func(i, j int) bool {
		return inputs[i].Sequence < inputs[j].Sequence
	})

	handoffs := make([]do.ProjectLinkHandoff, 0)
	for _, handoff := range state.Handoffs {
		if handoff.LinkID == linkID && handoff.AdminID == access.AdminID {
			handoffs = append(handoffs, handoff)
		}
	}
	sort.SliceStable(handoffs, func(i, j int) bool {
		return handoffs[i].CreatedAt.Before(handoffs[j].CreatedAt)
	})

	var latestLedger *do.SessionLedger
	for i := range state.Ledgers {
		ledger := state.Ledgers[i]
		if ledger.LinkID != linkID {
			continue
		}
		if latestLedger == nil || ledger.LedgerSeq > latestLedger.LedgerSeq {
			copied := ledger
			copied.VerifiedCommands = slices.Clone(ledger.VerifiedCommands)
			copied.UserDecisions = slices.Clone(ledger.UserDecisions)
			copied.UnfinishedItems = slices.Clone(ledger.UnfinishedItems)
			copied.UncertainItems = slices.Clone(ledger.UncertainItems)
			latestLedger = &copied
		}
	}

	return &do.ProjectLinkDetail{
		Link:         link,
		Inputs:       inputs,
		Handoffs:     handoffs,
		LatestLedger: latestLedger,
	}, nil
}

func ensureInputCapacity(state *do.ProjectLinkState) error {
	if len(state.Inputs) < consts.AIProjectLinkMaxInputs {
		return nil
	}
	for i, input := range state.Inputs {
		if input.Status == consts.AIProjectLinkInputCompleted ||
			input.Status == consts.AIProjectLinkInputFailed ||
			input.Status == consts.AIProjectLinkInputCancelled ||
			input.Status == consts.AIProjectLinkInputStaleArchived {
			state.Inputs = append(state.Inputs[:i], state.Inputs[i+1:]...)
			return nil
		}
	}
	return common.ParamErr.WithMsg("输入记录已达容量上限，请先清理待处理或待核对任务。")
}

func pruneOldestUnreferencedLedger(state *do.ProjectLinkState) {
	pinned := make(map[string]bool)
	for _, h := range state.Handoffs {
		if h.LedgerID != "" {
			pinned[h.LedgerID] = true
		}
	}
	latestByLink := make(map[string]do.SessionLedger)
	for _, l := range state.Ledgers {
		cur, ok := latestByLink[l.LinkID]
		if !ok || l.LedgerSeq > cur.LedgerSeq {
			latestByLink[l.LinkID] = l
		}
	}
	for _, l := range latestByLink {
		pinned[l.LedgerID] = true
	}
	for i, l := range state.Ledgers {
		if !pinned[l.LedgerID] {
			state.Ledgers = append(state.Ledgers[:i], state.Ledgers[i+1:]...)
			return
		}
	}
	if len(state.Ledgers) > 0 {
		state.Ledgers = state.Ledgers[1:]
	}
}
