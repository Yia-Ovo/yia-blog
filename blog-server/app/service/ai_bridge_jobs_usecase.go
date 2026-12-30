package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"time"
)

func (s *aiBridgeUseCases) SendBridge(ctx context.Context, id uint64, requestID, threadID, content string, attachmentIDs ...[]string) (*appresult.AIBridgeJob, error) {
	var files []string
	if len(attachmentIDs) > 0 {
		files = attachmentIDs[0]
	}
	return s.SendBridgeCommand(ctx, AIBridgeSendCommand{
		AdminID:       id,
		RequestID:     requestID,
		ThreadID:      threadID,
		Content:       content,
		AttachmentIDs: files,
	})
}

func (s *aiBridgeUseCases) SendBridgeCommand(ctx context.Context, cmd AIBridgeSendCommand) (*appresult.AIBridgeJob, error) {
	id, requestID, threadID, content := cmd.AdminID, cmd.RequestID, cmd.ThreadID, cmd.Content
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.imports == nil {
		return nil, common.PermissionErr
	}
	current, err := s.imports.Get(ctx, id, threadID)
	if err != nil {
		return nil, aiStorageError(err)
	}
	if err := s.domain.ActiveImportedThread(current, a, false); err != nil {
		return nil, err
	}
	if len(cmd.AttachmentIDs) > 0 && s.bridgeFiles == nil {
		return nil, common.ServerErr.WithMsg("电脑附件同步尚未配置。")
	}
	var result appresult.AIBridgeJob
	var apiCommand AISendCommand
	var apiConversation do.AIConversation
	var apiMemory string
	reserved, started := false, false
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		j, created, e := s.domain.CreateRoutedBridgeJob(st, a, version, requestID, threadID, content, time.Now(), cmd.AttachmentIDs)
		if e != nil {
			return e
		}
		if created && j.Executor == consts.AIBridgeExecutorAPI {
			if s.states == nil || s.imports == nil || s.provider == nil {
				return common.ServerErr.WithMsg("服务器回答尚未配置。")
			}

			if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
				return err
			}
			select {
			case s.worker <- struct{}{}:
				reserved = true
			default:
				return common.Errno{Code: 429, Msg: "AI 正在回答，请稍候再发送。"}
			}
			imported, err := s.imports.Get(ctx, id, threadID)
			if err != nil {
				return err
			}
			apiConversation, err = s.domain.BridgeAPIContext(st, a, imported, *j)
			if err != nil {
				return err
			}
			apiCommand = AISendCommand{AdminID: id, ConversationID: bridgeAPIConversationID(threadID), RequestID: requestID, Content: j.Content, ContextMode: consts.AIContextProject, ImportID: threadID, WebSearch: cmd.WebSearch, bridgeJobID: requestID}
			if err = s.domain.StartBridgeAPI(st, a, requestID, time.Now()); err != nil {
				return err
			}
			err = s.update(ctx, a, func(state *do.AIState) error {
				if err := s.domain.SeedImportedConversation(state, a, apiCommand.ConversationID, imported); err != nil {
					return err
				}
				c, created, err := s.domain.PrepareContextTurn(state, a, apiCommand.ConversationID, requestID, j.Content, time.Now(), consts.AIContextProject)
				if err != nil {
					return err
				}
				started = created
				apiMemory = s.domain.ContextMemory(state, consts.AIContextProject)
				if !created {
					if err := s.domain.BridgeAPIStartUnknown(st, a, requestID, time.Now()); err != nil {
						return err
					}
					return s.domain.ReconcileBridgeAPI(st, a, requestID, c, time.Now())
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		result = appresult.AIBridgeJobFromDO(*j)
		return nil
	})
	if reserved {
		if err == nil && started {

			go s.generate(apiCommand, apiConversation, apiMemory, true)
		} else {
			<-s.worker
		}
	}
	return &result, aiStorageError(err)
}

func (s *aiBridgeUseCases) ClaimBridge(ctx context.Context, token string, supportsAttachments ...bool) (*appresult.AIBridgeClaim, error) {
	return s.ClaimBridgeScheduled(ctx, token, AIBridgeClaimCommand{SupportsAttachments: len(supportsAttachments) > 0 && supportsAttachments[0]})
}

func (s *aiBridgeUseCases) ClaimBridgeScheduled(ctx context.Context, token string, cmd AIBridgeClaimCommand) (*appresult.AIBridgeClaim, error) {
	if !cmd.ConcurrentJobs && (len(cmd.ActiveJobs) > 0 || len(cmd.SkipThreadIDs) > 0) {
		return nil, common.ParamErr
	}
	lease, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	var result *appresult.AIBridgeClaim
	err = s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
			return err
		}
		var j *do.AIBridgeJob
		var e error
		if cmd.ConcurrentJobs {
			j, e = s.domain.ClaimBridgeConcurrent(st, a, lease, time.Now(), cmd.SupportsAttachments, cmd.ActiveJobs, cmd.SkipThreadIDs)
		} else {
			j, e = s.domain.ClaimBridgeJob(st, a, lease, time.Now(), cmd.SupportsAttachments)
		}
		if j != nil {
			result = &appresult.AIBridgeClaim{Job: appresult.AIBridgeJobFromDO(*j), Lease: j.Lease}
		}
		return e
	})
	return result, err
}

func (s *aiBridgeUseCases) ReportBridge(ctx context.Context, token string, c AIBridgeReportCommand) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		return s.domain.ReportBridgeJob(st, a, c.ID, c.Lease, c.Phase, c.TurnID, c.Message, time.Now())
	})
}
