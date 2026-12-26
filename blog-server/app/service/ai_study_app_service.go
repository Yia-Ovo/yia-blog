package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"time"
)

var errStudyReadOnly = errors.New("AI study read-only completed")

// conversationStudyBinding 仅延续服务器已固定的主题，普通项目聊天不会隐式开通公考训练。
func (s *AIAppService) conversationStudyBinding(ctx context.Context, access do.AIAccess, id string) (string, string, error) {
	var studyID, linkID string
	err := s.update(ctx, access, func(st *do.AIState) error {
		if c, err := s.domain.Conversation(st, access.AdminID, id); err == nil {
			studyID = c.StudyID
			if studyID != "" {
				linkID = c.OriginLinkID
			}
		}
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return "", "", aiStorageError(err)
	}
	return studyID, linkID, nil
}

// AIStudySaveCommand 独立于 HTTP DTO；完整原档由来源端明确提交。
type AIStudySaveCommand struct {
	StudyID                                     string
	OriginLinkID, RequestID                     string
	ExpectedRevision                            uint64
	Summary, Progress, PendingQuestion, Archive string
}

// ConfigureStudyMemory 在 IOC 注入独立项目训练记忆仓储。
func (s *AIAppService) ConfigureStudyMemory(storage repo.AIStudyMemoryRepo, domain *domainservice.AIStudyMemoryDomainService) {
	s.studyMemory, s.studyDomain = storage, domain
}

func (s *AIAppService) readStudy(ctx context.Context, access do.AIAccess, studyID string) (*do.AIStudyMemory, error) {
	if s.studyMemory == nil || s.studyDomain == nil {
		return nil, common.ServerErr.WithMsg("云端训练记忆尚未配置。")
	}
	var value do.AIStudyMemory
	err := s.studyMemory.Update(ctx, access.AdminID, studyID, func(st *do.AIStudyMemory) error {
		if err := s.studyDomain.Authorize(st, access); err != nil {
			return err
		}
		value = *st
		value.RecentTurns = append([]do.AIStudyTurn(nil), st.RecentTurns...)
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return nil, aiStorageError(err)
	}
	return &value, nil
}

// studySource 先读取已核验的快照，首次保存必须核对真实已归属项目。
// 各仓储依次读取，不在 AIState 或 Study 锁内调用其他仓储。
func (s *AIAppService) studySource(ctx context.Context, access do.AIAccess, linkID string, topic ...string) (*do.AIStudyMemory, error) {
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if s.studyDomain == nil || s.studyMemory == nil {
		return nil, common.ServerErr.WithMsg("云端训练记忆尚未配置。")
	}
	var projectID string
	err := s.update(ctx, access, func(st *do.AIState) error {
		var saved bool
		var e error
		saved, e = s.domain.SavedStudySource(st, access, linkID)
		if e != nil {
			return e
		}
		if saved {
			projectID, e = s.domain.SavedStudyProjectID(st, access, linkID)
			if e != nil {
				return e
			}
		}
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return nil, aiStorageError(err)
	}
	if projectID == "" && (s.projectLinks == nil || s.projectLinkDomain == nil) {
		return nil, common.ServerErr.WithMsg("项目互通接续尚未配置。")
	}
	if projectID == "" {
		current, _, err := s.projectLinkDomain.AuthorizeOwner(ctx, access.AdminID)
		if err != nil {
			return nil, err
		}
		err = s.projectLinks.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
			source, e := s.projectLinkDomain.BuildProjectLinkContinuation(st, current, linkID, time.Now())
			if e != nil {
				return e
			}
			projectID = source.ProjectID
			return errStudyReadOnly
		})
		if err != nil && !errors.Is(err, errStudyReadOnly) {
			return nil, aiStorageError(err)
		}
	}
	requested := ""
	if len(topic) != 0 {
		requested = topic[0]
	}
	studyID, err := s.studyDomain.ResolveStudyKey(access, projectID, requested)
	if err != nil {
		return nil, err
	}
	value, err := s.readStudy(ctx, access, studyID)
	if err != nil {
		return nil, err
	}
	// 来源是本次已核验的关联，记忆身份保持 project + study，不按临时 Link 复制。
	value.OriginLinkID = linkID
	return value, nil
}

// Study 每次复核当前资料所有者资格，读取不会改写任何存档。
func (s *AIAppService) Study(ctx context.Context, adminID uint64, linkID string, topic ...string) (*do.AIStudyMemory, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	return s.studySource(ctx, access, linkID, topic...)
}

func (s *AIAppService) saveStudy(ctx context.Context, access do.AIAccess, cmd AIStudySaveCommand, checkpoint ...[]do.AIStudyTurn) (*do.AIStudyMemory, error) {
	source, err := s.studySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	var value *do.AIStudyMemory
	err = s.studyMemory.Update(ctx, access.AdminID, source.StudyID, func(st *do.AIStudyMemory) error {
		previousOrigin, previousRevision := st.OriginLinkID, st.Revision
		st.OriginLinkID = cmd.OriginLinkID
		var e error
		if len(checkpoint) != 0 {
			value, e = s.studyDomain.SaveCheckpoint(st, access, cmd.RequestID, cmd.ExpectedRevision, cmd.Summary, cmd.Progress, cmd.PendingQuestion, cmd.Archive, checkpoint[0], time.Now())
		} else {
			value, e = s.studyDomain.Save(st, access, cmd.RequestID, cmd.ExpectedRevision, cmd.Summary, cmd.Progress, cmd.PendingQuestion, cmd.Archive, time.Now())
		}
		if e == nil && st.Revision == previousRevision {
			st.OriginLinkID = previousOrigin
		}
		return e
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	value.OriginLinkID = cmd.OriginLinkID
	return value, nil
}

// SaveStudy 仅在原档和快照实际提交后返回成功回执。
func (s *AIAppService) SaveStudy(ctx context.Context, adminID uint64, cmd AIStudySaveCommand) (*do.AIStudyMemory, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	source, err := s.studySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	lease, err := s.acquireStudy(access.AdminID, source.StudyID)
	if err != nil {
		return nil, err
	}
	defer s.releaseStudy(lease)
	return s.saveStudy(ctx, access, cmd)
}

func (s *AIAppService) studyDeviceAccess(ctx context.Context, token string) (do.AIAccess, error) {
	id, parts, err := bridgeCredentialID(token, 3)
	if err != nil {
		return do.AIAccess{}, err
	}
	access, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return do.AIAccess{}, err
	}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, access, parts[1], bridgeHash(token), version); err != nil {
			return err
		}
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return do.AIAccess{}, aiStorageError(err)
	}
	return access, nil
}

func (s *AIAppService) DeviceStudy(ctx context.Context, token, linkID string, topic ...string) (*do.AIStudyMemory, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.deviceStudySource(ctx, access, linkID, topic...)
}

func (s *AIAppService) DeviceSaveStudy(ctx context.Context, token string, cmd AIStudySaveCommand) (*do.AIStudyMemory, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	source, err := s.deviceStudySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	lease, err := s.acquireStudy(access.AdminID, source.StudyID)
	if err != nil {
		return nil, err
	}
	defer s.releaseStudy(lease)
	return s.saveStudy(ctx, access, cmd)
}
