package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"sort"
	"time"
	"unicode/utf8"
)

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
