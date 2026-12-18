package convert

import (
	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"slices"
	"time"
)

// AIProjectLinkStateToModel 将领域状态显式转换为持久化模型（固定 Version=1）。
func AIProjectLinkStateToModel(s *do.ProjectLinkState) model.AIProjectLinkStateModel {
	if s == nil {
		return model.AIProjectLinkStateModel{
			Version:  consts.AIProjectLinkStateVersion,
			Links:    []model.AIProjectLinkModel{},
			Inputs:   []model.AIProjectLinkInputModel{},
			Handoffs: []model.AIProjectLinkHandoffModel{},
			Ledgers:  []model.AISessionLedgerModel{},
		}
	}
	m := model.AIProjectLinkStateModel{
		Version:  consts.AIProjectLinkStateVersion,
		AdminID:  s.AdminID,
		Links:    make([]model.AIProjectLinkModel, 0, len(s.Links)),
		Inputs:   make([]model.AIProjectLinkInputModel, 0, len(s.Inputs)),
		Handoffs: make([]model.AIProjectLinkHandoffModel, 0, len(s.Handoffs)),
		Ledgers:  make([]model.AISessionLedgerModel, 0, len(s.Ledgers)),
	}
	for _, l := range s.Links {
		m.Links = append(m.Links, model.AIProjectLinkModel{
			LinkID:               l.LinkID,
			AdminID:              l.AdminID,
			ProjectID:            l.ProjectID,
			WorkspaceID:          l.WorkspaceID,
			WorkspaceLabel:       l.WorkspaceLabel,
			Engine:               l.Engine,
			NativeSessionID:      l.NativeSessionID,
			InstanceID:           l.InstanceID,
			DeviceID:             l.DeviceID,
			Enabled:              l.Enabled,
			SwitchEpoch:          l.SwitchEpoch,
			LastAcceptedSequence: l.LastAcceptedSequence,
			WriterState:          l.WriterState,
			AllowSolFallback:     l.AllowSolFallback,
			Capabilities: model.AIProjectLinkCapabilitiesModel{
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
		})
	}
	for _, in := range s.Inputs {
		m.Inputs = append(m.Inputs, model.AIProjectLinkInputModel{
			RequestID:       in.RequestID,
			LinkID:          in.LinkID,
			AdminID:         in.AdminID,
			SwitchEpoch:     in.SwitchEpoch,
			Sequence:        in.Sequence,
			Source:          in.Source,
			Engine:          in.Engine,
			NativeSessionID: in.NativeSessionID,
			TurnID:          in.TurnID,
			Content:         in.Content,
			AttachmentIDs:   slices.Clone(in.AttachmentIDs),
			Status:          in.Status,
			Lease:           in.Lease,
			LeaseUntil:      in.LeaseUntil,
			Answer:          in.Answer,
			Message:         in.Message,
			ReviewedAt:      cloneTimePtr(in.ReviewedAt),
			CreatedAt:       in.CreatedAt,
			UpdatedAt:       in.UpdatedAt,
		})
	}
	for _, h := range s.Handoffs {
		m.Handoffs = append(m.Handoffs, model.AIProjectLinkHandoffModel{
			HandoffID:                 h.HandoffID,
			LinkID:                    h.LinkID,
			AdminID:                   h.AdminID,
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
		})
	}
	for _, l := range s.Ledgers {
		cmds := make([]model.AILedgerCommandRecordModel, 0, len(l.VerifiedCommands))
		for _, c := range l.VerifiedCommands {
			cmds = append(cmds, model.AILedgerCommandRecordModel{
				Command:    c.Command,
				ExitCode:   c.ExitCode,
				Summary:    c.Summary,
				ExecutedAt: c.ExecutedAt,
			})
		}
		m.Ledgers = append(m.Ledgers, model.AISessionLedgerModel{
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
		})
	}
	return m
}

// AIProjectLinkStateFromModel 将持久化模型显式还原为领域状态。
func AIProjectLinkStateFromModel(m model.AIProjectLinkStateModel) do.ProjectLinkState {
	s := do.ProjectLinkState{
		Version:  m.Version,
		AdminID:  m.AdminID,
		Links:    make([]do.ProjectLink, 0, len(m.Links)),
		Inputs:   make([]do.ProjectLinkInput, 0, len(m.Inputs)),
		Handoffs: make([]do.ProjectLinkHandoff, 0, len(m.Handoffs)),
		Ledgers:  make([]do.SessionLedger, 0, len(m.Ledgers)),
	}
	for _, l := range m.Links {
		s.Links = append(s.Links, do.ProjectLink{
			LinkID:               l.LinkID,
			AdminID:              l.AdminID,
			ProjectID:            l.ProjectID,
			WorkspaceID:          l.WorkspaceID,
			WorkspaceLabel:       l.WorkspaceLabel,
			Engine:               l.Engine,
			NativeSessionID:      l.NativeSessionID,
			InstanceID:           l.InstanceID,
			DeviceID:             l.DeviceID,
			Enabled:              l.Enabled,
			SwitchEpoch:          l.SwitchEpoch,
			LastAcceptedSequence: l.LastAcceptedSequence,
			WriterState:          l.WriterState,
			AllowSolFallback:     l.AllowSolFallback,
			Capabilities: do.ProjectLinkCapabilities{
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
		})
	}
	for _, in := range m.Inputs {
		s.Inputs = append(s.Inputs, do.ProjectLinkInput{
			RequestID:       in.RequestID,
			LinkID:          in.LinkID,
			AdminID:         in.AdminID,
			SwitchEpoch:     in.SwitchEpoch,
			Sequence:        in.Sequence,
			Source:          in.Source,
			Engine:          in.Engine,
			NativeSessionID: in.NativeSessionID,
			TurnID:          in.TurnID,
			Content:         in.Content,
			AttachmentIDs:   slices.Clone(in.AttachmentIDs),
			Status:          in.Status,
			Lease:           in.Lease,
			LeaseUntil:      in.LeaseUntil,
			Answer:          in.Answer,
			Message:         in.Message,
			ReviewedAt:      cloneTimePtr(in.ReviewedAt),
			CreatedAt:       in.CreatedAt,
			UpdatedAt:       in.UpdatedAt,
		})
	}
	for _, h := range m.Handoffs {
		s.Handoffs = append(s.Handoffs, do.ProjectLinkHandoff{
			HandoffID:                 h.HandoffID,
			LinkID:                    h.LinkID,
			AdminID:                   h.AdminID,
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
		})
	}
	for _, l := range m.Ledgers {
		cmds := make([]do.LedgerCommandRecord, 0, len(l.VerifiedCommands))
		for _, c := range l.VerifiedCommands {
			cmds = append(cmds, do.LedgerCommandRecord{
				Command:    c.Command,
				ExitCode:   c.ExitCode,
				Summary:    c.Summary,
				ExecutedAt: c.ExecutedAt,
			})
		}
		s.Ledgers = append(s.Ledgers, do.SessionLedger{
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
		})
	}
	return s
}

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
