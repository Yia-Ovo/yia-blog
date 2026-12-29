package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func (s *AIAppService) ConfigureBridge(r repo.AIBridgeRepo) { s.bridge = r }

func bridgeRandom() (string, error) {
	var b [24]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}
func bridgeHash(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:]) }

func (s *AIAppService) bridgeOwner(ctx context.Context, id uint64) (do.AIAccess, uint64, error) {
	if !s.enabled || s.bridge == nil {
		return do.AIAccess{}, 0, common.ServerErr.WithMsg("电脑同步尚未配置。")
	}
	return s.domain.BridgeAccess(ctx, id)
}

func (s *AIAppService) Bridge(ctx context.Context, id uint64) (*dto.AIBridgeView, error) {
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	activeImports, err := s.activeImportIDs(ctx, a)
	if err != nil {
		return nil, err
	}
	v := &dto.AIBridgeView{ThreadIDs: []string{}, Jobs: []dto.AIBridgeJob{}}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthorizeBridge(st, a); err != nil {
			return err
		}
		if err := s.pruneBridgeAttachments(ctx, st, a, time.Now()); err != nil {
			return err
		}
		if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
			return err
		}
		s.domain.ExpireBridge(st, time.Now())
		d := st.Device
		if d.TokenVersion == version {
			v.DeviceID = d.ID
			v.DeviceName = d.Name
			v.LastSeen = d.LastSeen
			v.Online = d.ID != "" && time.Since(d.LastSeen) < consts.AIBridgeOnlineDuration
			v.ThreadIDs, err = s.domain.ActiveBridgeThreadIDs(st, a, activeImports)
			if err != nil {
				return err
			}
		}
		for _, j := range st.Jobs {
			v.Jobs = append(v.Jobs, convert.AIBridgeJobToDTO(j))
		}
		filesEnabled, err := s.domain.BridgeAttachmentsEnabled(st, a, version)
		if err != nil {
			return err
		}
		v.FilesEnabled = s.bridgeFiles != nil && filesEnabled
		return nil
	})
	return v, aiStorageError(err)
}

func (s *AIAppService) PairBridge(ctx context.Context, id uint64) (*dto.AIBridgePair, error) {
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	r, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	code := fmt.Sprintf("%d.%s", id, r)
	now := time.Now()
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error { return s.domain.PairBridge(st, a, bridgeHash(code), version, now) })
	return &dto.AIBridgePair{Code: code, ExpiresAt: now.Add(consts.AIBridgePairDuration)}, aiStorageError(err)
}

func (s *AIAppService) RevokeBridge(ctx context.Context, id uint64) error {
	a, _, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return aiStorageError(s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error { return s.domain.RevokeBridge(st, a, time.Now()) }))
}

func bridgeCredentialID(value string, parts int) (uint64, []string, error) {
	v := strings.Split(value, ".")
	if len(v) != parts || len(value) > 200 {
		return 0, nil, common.PermissionErr
	}
	id, err := strconv.ParseUint(v[0], 10, 64)
	if err != nil || id == 0 {
		return 0, nil, common.PermissionErr
	}
	return id, v, nil
}

func (s *AIAppService) RegisterBridge(ctx context.Context, code, name string) (*dto.AIBridgeRegistration, error) {
	id, _, err := bridgeCredentialID(code, 2)
	if err != nil {
		return nil, err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	device, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	secret, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	token := fmt.Sprintf("%d.%s.%s", id, device, secret)
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		return s.domain.RegisterBridge(st, a, bridgeHash(code), device, name, bridgeHash(token), version, time.Now())
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	return &dto.AIBridgeRegistration{DeviceID: device, Token: token}, nil
}

func (s *AIAppService) bridgeDevice(ctx context.Context, token string, change func(*do.AIBridgeState, do.AIAccess) error) error {
	id, v, err := bridgeCredentialID(token, 3)
	if err != nil {
		return err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return aiStorageError(s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, a, v[1], bridgeHash(token), version); err != nil {
			return err
		}
		if err := s.pruneBridgeAttachments(ctx, st, a, time.Now()); err != nil {
			return err
		}
		st.Device.LastSeen = time.Now()
		return change(st, a)
	}))
}

func (s *AIAppService) BridgeHeartbeat(ctx context.Context, token string, supportsAttachments ...bool) error {
	supports := len(supportsAttachments) > 0 && supportsAttachments[0]
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		return s.domain.SetBridgeAttachmentSupport(st, a, supports)
	})
}

func (s *AIAppService) SyncBridgeThread(ctx context.Context, token string, value do.AIImportedThread) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		value.AdminID = a.AdminID
		if err := s.domain.ValidateImportedThread(&value, a, true); err != nil {
			return err
		}
		if s.imports == nil {
			return common.ServerErr
		}
		if err := s.imports.Put(ctx, value); err != nil {
			return err
		}
		current, err := s.imports.Get(ctx, a.AdminID, value.ID)
		if err != nil {
			return err
		}
		return s.domain.RefreshBridgeImportedThread(st, a, current)
	})
}

// SyncBridgeCatalog 不读取或重放桌面历史；正文无法导出的旧会话仍可更新目录状态。
func (s *AIAppService) SyncBridgeCatalog(ctx context.Context, token string, entries []do.AIImportCatalogEntry, observedAt time.Time) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, access do.AIAccess) error {
		if err := s.domain.ValidateImportCatalog(access, entries, observedAt); err != nil {
			return err
		}
		if s.imports == nil {
			return common.ServerErr
		}
		if err := s.imports.UpdateCatalog(ctx, access.AdminID, entries, observedAt); err != nil {
			return err
		}
		for _, entry := range entries {
			value, err := s.imports.Get(ctx, access.AdminID, entry.ID)
			if err != nil {
				if cause, ok := err.(common.Errno); ok && cause.Code == common.ParamErr.Code {
					continue
				}
				return err
			}
			if err := s.domain.RefreshBridgeImportedThread(st, access, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// AIBridgeSendCommand 封装原聊天接续发送参数；AdminID 来自鉴权上下文，不直接依赖 HTTP DTO。
type AIBridgeSendCommand struct {
	AdminID                      uint64
	RequestID, ThreadID, Content string
	AttachmentIDs                []string
	WebSearch                    *bool
}

func (s *AIAppService) SendBridge(ctx context.Context, id uint64, requestID, threadID, content string, attachmentIDs ...[]string) (*dto.AIBridgeJob, error) {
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

func (s *AIAppService) SendBridgeCommand(ctx context.Context, cmd AIBridgeSendCommand) (*dto.AIBridgeJob, error) {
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
	var result dto.AIBridgeJob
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
			// 先补回已保存但回执未落盘的答复，保证下一条问题能带入上一轮上下文。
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
		result = convert.AIBridgeJobToDTO(*j)
		return nil
	})
	if reserved {
		if err == nil && started {
			// AI 意图与执行端均已落盘；丢失 HTTP 回执不改变后台启动次数。
			go s.generate(apiCommand, apiConversation, apiMemory, true)
		} else {
			<-s.worker
		}
	}
	return &result, aiStorageError(err)
}

func bridgeAPIConversationID(threadID string) string {
	hash := sha256.Sum256([]byte(threadID))
	return "bridge-api-" + hex.EncodeToString(hash[:16])
}

func (s *AIAppService) publishBridgeAPIResult(ctx context.Context, id uint64, requestID string, conversation *do.AIConversation) error {
	a, _, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		return s.domain.ReconcileBridgeAPI(st, a, requestID, conversation, time.Now())
	})
}

func (s *AIAppService) reconcileBridgeAPIResults(ctx context.Context, a do.AIAccess, st *do.AIBridgeState) error {
	if s.states == nil {
		return nil
	}
	needsReconcile := false
	for _, job := range st.Jobs {
		if job.Executor == consts.AIBridgeExecutorAPI && job.Status != consts.AIBridgeCompleted && job.Status != consts.AIBridgeCancelled {
			needsReconcile = true
			break
		}
	}
	if !needsReconcile {
		return nil
	}
	// 一次读取完整 AI 状态核对所有回执，避免历史增多后逐条反复读写大文件。
	return s.update(ctx, a, func(state *do.AIState) error {
		s.domain.ExpirePending(state, time.Now())
		for _, job := range st.Jobs {
			if job.Executor != consts.AIBridgeExecutorAPI || job.Status == consts.AIBridgeCompleted || job.Status == consts.AIBridgeCancelled {
				continue
			}
			c, err := s.domain.Conversation(state, a.AdminID, bridgeAPIConversationID(job.ThreadID))
			if err != nil {
				continue
			}
			if err := s.domain.ReconcileBridgeAPI(st, a, job.ID, c, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *AIAppService) BridgeOfflineHistory(ctx context.Context, token, threadID string) (*dto.AIBridgeOfflineHistory, error) {
	id, v, err := bridgeCredentialID(token, 3)
	if err != nil {
		return nil, err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &dto.AIBridgeOfflineHistory{Jobs: []dto.AIBridgeJob{}}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, a, v[1], bridgeHash(token), version); err != nil {
			return err
		}
		if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
			return err
		}
		jobs, err := s.domain.BridgeAPIHistory(st, a, threadID)
		if err != nil {
			return err
		}
		for _, job := range jobs {
			result.Jobs = append(result.Jobs, convert.AIBridgeJobToDTO(job))
		}
		return nil
	})
	return result, aiStorageError(err)
}

func (s *AIAppService) ClaimBridge(ctx context.Context, token string, supportsAttachments ...bool) (*dto.AIBridgeClaim, error) {
	return s.ClaimBridgeScheduled(ctx, token, AIBridgeClaimCommand{SupportsAttachments: len(supportsAttachments) > 0 && supportsAttachments[0]})
}

// AIBridgeClaimCommand 不依赖HTTP DTO，旧设备沿用原合同。
type AIBridgeClaimCommand struct {
	SupportsAttachments, ConcurrentJobs bool
	ActiveJobs                          []do.AIBridgeHeldJob
	SkipThreadIDs                       []string
}

func (s *AIAppService) ClaimBridgeScheduled(ctx context.Context, token string, cmd AIBridgeClaimCommand) (*dto.AIBridgeClaim, error) {
	if !cmd.ConcurrentJobs && (len(cmd.ActiveJobs) > 0 || len(cmd.SkipThreadIDs) > 0) {
		return nil, common.ParamErr
	}
	lease, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	var result *dto.AIBridgeClaim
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
			result = &dto.AIBridgeClaim{Job: convert.AIBridgeJobToDTO(*j), Lease: j.Lease}
		}
		return e
	})
	return result, err
}

type AIBridgeReportCommand struct{ ID, Lease, Phase, TurnID, Message string }

func (s *AIAppService) ReportBridge(ctx context.Context, token string, c AIBridgeReportCommand) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		return s.domain.ReportBridgeJob(st, a, c.ID, c.Lease, c.Phase, c.TurnID, c.Message, time.Now())
	})
}
