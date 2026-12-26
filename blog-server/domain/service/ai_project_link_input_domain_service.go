package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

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
	case consts.AIProjectLinkInputQueued,
		consts.AIProjectLinkInputRunning,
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
	if err := ensureTerminalInputAdmission(state, link, status); err != nil { return nil, err }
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
