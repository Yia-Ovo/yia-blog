package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"context"
)

// ---- Device 端用例 ----

func (s *AIProjectLinkAppService) RegisterLink(ctx context.Context, cmd AIProjectLinkRegisterCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	generatedLinkID, err := projectLinkRandomToken("lnk_")
	if err != nil {
		return nil, common.ServerErr
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.RegisterLink(st, access, deviceID, generatedLinkID, do.ProjectLinkRegisterParams{
			LinkID:           cmd.LinkID,
			ProjectID:        cmd.ProjectID,
			WorkspaceID:      cmd.WorkspaceID,
			WorkspaceLabel:   cmd.WorkspaceLabel,
			Engine:           cmd.Engine,
			NativeSessionID:  cmd.NativeSessionID,
			InstanceID:       cmd.InstanceID,
			AllowSolFallback: cmd.AllowSolFallback,
			Capabilities:     cmd.Capabilities,
			HistoryAnchor:    cmd.HistoryAnchor,
		}, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) DisableLinkByDevice(ctx context.Context, cmd AIProjectLinkDeviceDisableCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.DisableLinkByDevice(st, access, deviceID, cmd.LinkID, cmd.InstanceID, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtimeDisabled(result)
	return &result, nil
}

func (s *AIProjectLinkAppService) Heartbeat(ctx context.Context, cmd AIProjectLinkHeartbeatCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.Heartbeat(st, access, deviceID, do.ProjectLinkHeartbeatParams{
			LinkID:       cmd.LinkID,
			InstanceID:   cmd.InstanceID,
			SwitchEpoch:  cmd.SwitchEpoch,
			WriterState:  cmd.WriterState,
			Capabilities: cmd.Capabilities,
		}, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.LinkID, result.SwitchEpoch, "writer_state", "", result.WriterState, "", false)
	return &result, nil
}

func (s *AIProjectLinkAppService) MirrorTerminalInput(ctx context.Context, cmd AIProjectLinkMirrorInputCommand) (*do.ProjectLinkInput, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLinkInput
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, e := s.domain.MirrorTerminalInput(st, access, deviceID, do.ProjectLinkMirrorInputParams{
			LinkID:      cmd.LinkID,
			RequestID:   cmd.RequestID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
			Content:     cmd.Content,
			Status:      cmd.Status,
			TurnID:      cmd.TurnID,
			Answer:      cmd.Answer,
			Message:     cmd.Message,
		}, now)
		if e != nil {
			return e
		}
		result = *input
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	if result.Status == "queued" { s.notifyRealtime(access.AdminID, result.LinkID, result.SwitchEpoch, "input_queued", result.RequestID, "", "", true) }
	return &result, nil
}

func (s *AIProjectLinkAppService) ClaimInput(ctx context.Context, cmd AIProjectLinkClaimCommand) (*do.ProjectLinkInput, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	lease, err := projectLinkRandomToken("lse_")
	if err != nil {
		return nil, common.ServerErr
	}
	var result *do.ProjectLinkInput
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, e := s.domain.ClaimInput(st, access, deviceID, do.ProjectLinkClaimParams{
			LinkID:      cmd.LinkID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
		}, lease, now)
		if e != nil {
			return e
		}
		if input != nil {
			copied := *input
			result = &copied
		}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return result, nil
}

func (s *AIProjectLinkAppService) ReportInput(ctx context.Context, cmd AIProjectLinkReportCommand) (*AIProjectLinkReportResult, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result AIProjectLinkReportResult
	var writerState string
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, stale, e := s.domain.ReportInput(st, access, deviceID, do.ProjectLinkReportParams{
			LinkID:      cmd.LinkID,
			RequestID:   cmd.RequestID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
			Lease:       cmd.Lease,
			Phase:       cmd.Phase,
			TurnID:      cmd.TurnID,
			Answer:      cmd.Answer,
			Message:     cmd.Message,
		}, now)
		if e != nil {
			return e
		}
		result = AIProjectLinkReportResult{Input: *input, StaleArchived: stale}
		if !stale {
			detail, e := s.domain.GetLinkDetail(st, access, input.LinkID, now)
			if e != nil {
				return e
			}
			writerState = detail.Link.WriterState
		}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	if !result.StaleArchived {
		s.notifyRealtime(access.AdminID, result.Input.LinkID, result.Input.SwitchEpoch, "writer_state", result.Input.RequestID, writerState, "", false)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) UploadLedger(ctx context.Context, cmd AIProjectLinkLedgerCommand) (*do.SessionLedger, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.SessionLedger
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		ledger, e := s.domain.UploadLedger(st, access, deviceID, cmd.InstanceID, cmd.Ledger, now)
		if e != nil {
			return e
		}
		result = *ledger
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) AckStopHandoff(ctx context.Context, cmd AIProjectLinkAckStopCommand) (*AIProjectLinkAckStopResult, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result AIProjectLinkAckStopResult
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		handoff, link, e := s.domain.AckStopHandoff(st, access, deviceID, do.ProjectLinkAckStopParams{
			HandoffID:   cmd.HandoffID,
			InstanceID:  cmd.InstanceID,
			LedgerID:    cmd.LedgerID,
			SolReady:    cmd.SolReady,
			ToSessionID: cmd.ToSessionID,
		}, now)
		if e != nil {
			return e
		}
		result = AIProjectLinkAckStopResult{Handoff: *handoff, Link: *link}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.Link.LinkID, result.Link.SwitchEpoch, "handoff_stage", "", result.Link.WriterState, result.Handoff.Stage, false, result.Handoff)
	if s.realtime != nil && result.Link.SwitchEpoch != result.Handoff.FromEpoch {
		s.realtime.DisconnectDevice(access.AdminID, result.Link.LinkID, result.Handoff.FromEpoch)
	}
	return &result, nil
}
