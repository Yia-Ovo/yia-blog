package convert

import (
	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"slices"
	"time"
)

// AIProjectLinkToDTO 投影绑定视图；剥离内部归属字段并计算在线状态。
func AIProjectLinkToDTO(l do.ProjectLink, now time.Time) dto.AIProjectLinkView {
	online := l.Enabled && !l.LastHeartbeatAt.IsZero() && l.LastHeartbeatAt.Add(consts.AIProjectLinkOnlineDuration).After(now)
	return dto.AIProjectLinkView{
		LinkID:               l.LinkID,
		ProjectID:            l.ProjectID,
		WorkspaceID:          l.WorkspaceID,
		WorkspaceLabel:       l.WorkspaceLabel,
		Engine:               l.Engine,
		NativeSessionID:      l.NativeSessionID,
		InstanceID:           l.InstanceID,
		DeviceID:             l.DeviceID,
		Enabled:              l.Enabled,
		Online:               online,
		SwitchEpoch:          l.SwitchEpoch,
		LastAcceptedSequence: l.LastAcceptedSequence,
		WriterState:          l.WriterState,
		AllowSolFallback:     l.AllowSolFallback,
		Capabilities: dto.AIProjectLinkCapabilitiesDTO{
			Protocol:               l.Capabilities.Protocol,
			SupportsResume:         l.Capabilities.SupportsResume,
			SupportsInterrupt:      l.Capabilities.SupportsInterrupt,
			SupportsAttachments:    l.Capabilities.SupportsAttachments,
			SupportsRemoteApproval: l.Capabilities.SupportsRemoteApproval,
		},
		HistoryAnchor:   l.HistoryAnchor,
		LastLedgerSeq:   l.LastLedgerSeq,
		CreatedAt:       l.CreatedAt,
		UpdatedAt:       l.UpdatedAt,
		LastHeartbeatAt: l.LastHeartbeatAt,
		DisabledAt:      cloneTimePtr(l.DisabledAt),
	}
}

// AIProjectLinkInputToDTO 投影输入视图，严格不暴露 Lease 与 LeaseUntil。
func AIProjectLinkInputToDTO(in do.ProjectLinkInput) dto.AIProjectLinkInputView {
	return dto.AIProjectLinkInputView{
		RequestID:       in.RequestID,
		LinkID:          in.LinkID,
		SwitchEpoch:     in.SwitchEpoch,
		Sequence:        in.Sequence,
		Source:          in.Source,
		Engine:          in.Engine,
		NativeSessionID: in.NativeSessionID,
		TurnID:          in.TurnID,
		Content:         in.Content,
		AttachmentIDs:   slices.Clone(in.AttachmentIDs),
		Status:          in.Status,
		Answer:          in.Answer,
		Message:         in.Message,
		ReviewedAt:      cloneTimePtr(in.ReviewedAt),
		CreatedAt:       in.CreatedAt,
		UpdatedAt:       in.UpdatedAt,
	}
}

// AIProjectLinkClaimToDTO 构造设备端领取响应；无待领取任务时返回空字段对象。
func AIProjectLinkClaimToDTO(in *do.ProjectLinkInput) *dto.AIProjectLinkClaimResp {
	if in == nil {
		return &dto.AIProjectLinkClaimResp{}
	}
	view := AIProjectLinkInputToDTO(*in)
	return &dto.AIProjectLinkClaimResp{
		Input:      &view,
		Lease:      in.Lease,
		LeaseUntil: in.LeaseUntil,
	}
}

// AIProjectLinkHandoffToDTO 投影接力状态机记录。
func AIProjectLinkHandoffToDTO(h do.ProjectLinkHandoff) dto.AIProjectLinkHandoffView {
	return dto.AIProjectLinkHandoffView{
		HandoffID:                 h.HandoffID,
		LinkID:                    h.LinkID,
		FromEpoch:                 h.FromEpoch,
		ToEpoch:                   h.ToEpoch,
		FromEngine:                h.FromEngine,
		FromSessionID:             h.FromSessionID,
		ToEngine:                  h.ToEngine,
		ToSessionID:               h.ToSessionID,
		TriggerReason:             h.TriggerReason,
		Stage:                     h.Stage,
		StopConfirmedAt:           cloneTimePtr(h.StopConfirmedAt),
		StopConfirmedByInstanceID: h.StopConfirmedByInstanceID,
		LedgerID:                  h.LedgerID,
		LedgerDigest:              h.LedgerDigest,
		UncertainInputID:          h.UncertainInputID,
		CreatedAt:                 h.CreatedAt,
		UpdatedAt:                 h.UpdatedAt,
	}
}

// AISessionLedgerToDTO 投影 SessionLedger 摘要视图。
func AISessionLedgerToDTO(l do.SessionLedger) dto.AISessionLedgerView {
	cmds := make([]dto.AILedgerCommandRecordDTO, 0, len(l.VerifiedCommands))
	for _, c := range l.VerifiedCommands {
		cmds = append(cmds, dto.AILedgerCommandRecordDTO{
			Command:    c.Command,
			ExitCode:   c.ExitCode,
			Summary:    c.Summary,
			ExecutedAt: c.ExecutedAt,
		})
	}
	return dto.AISessionLedgerView{
		LedgerID:         l.LedgerID,
		LinkID:           l.LinkID,
		Engine:           l.Engine,
		NativeSessionID:  l.NativeSessionID,
		SwitchEpoch:      l.SwitchEpoch,
		LedgerSeq:        l.LedgerSeq,
		CapturedAt:       l.CapturedAt,
		GitHead:          l.GitHead,
		GitBranch:        l.GitBranch,
		GitStatusSummary: l.GitStatusSummary,
		GitDiffStat:      l.GitDiffStat,
		VerifiedCommands: cmds,
		UserDecisions:    slices.Clone(l.UserDecisions),
		UnfinishedItems:  slices.Clone(l.UnfinishedItems),
		UncertainItems:   slices.Clone(l.UncertainItems),
		TranscriptAnchor: l.TranscriptAnchor,
		ContentSHA256:    l.ContentSHA256,
	}
}

// AIProjectLinkDetailToDTO 投影单个绑定的完整详情视图。
func AIProjectLinkDetailToDTO(detail *do.ProjectLinkDetail, now time.Time) *dto.AIProjectLinkDetailResp {
	if detail == nil {
		return nil
	}
	inputs := make([]dto.AIProjectLinkInputView, 0, len(detail.Inputs))
	for _, in := range detail.Inputs {
		inputs = append(inputs, AIProjectLinkInputToDTO(in))
	}
	handoffs := make([]dto.AIProjectLinkHandoffView, 0, len(detail.Handoffs))
	for _, h := range detail.Handoffs {
		handoffs = append(handoffs, AIProjectLinkHandoffToDTO(h))
	}
	var latest *dto.AISessionLedgerView
	if detail.LatestLedger != nil {
		v := AISessionLedgerToDTO(*detail.LatestLedger)
		latest = &v
	}
	return &dto.AIProjectLinkDetailResp{
		Link:         AIProjectLinkToDTO(detail.Link, now),
		Inputs:       inputs,
		Handoffs:     handoffs,
		LatestLedger: latest,
	}
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
