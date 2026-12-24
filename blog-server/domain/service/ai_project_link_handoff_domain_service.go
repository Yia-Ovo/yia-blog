package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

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
