package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"slices"
	"sort"
	"strings"
	"time"
)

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
