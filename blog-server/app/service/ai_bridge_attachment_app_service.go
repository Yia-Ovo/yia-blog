package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"time"
)

// AIBridgeAttachmentCommand 来自 HTTP multipart；AdminID 来自鉴权上下文，其余绑定由 Domain 维护。
type AIBridgeAttachmentCommand struct {
	AdminID                       uint64
	ID, ThreadID, Name, MediaType string
	Data                          []byte
}

func (s *AIAppService) ConfigureBridgeAttachments(files repo.AIBridgeAttachmentRepo) {
	s.bridgeFiles = files
}

func (s *AIAppService) pruneBridgeAttachments(ctx context.Context, st *do.AIBridgeState, a do.AIAccess, now time.Time) error {
	if s.bridgeFiles == nil {
		return nil
	}
	removed, plan, err := s.domain.PrepareBridgeAttachmentCleanup(st, a, now)
	if err != nil {
		return err
	}
	for _, file := range removed {
		if err := s.bridgeFiles.Delete(ctx, a.AdminID, file.ID); err != nil {
			return err
		}
	}
	return s.bridgeFiles.Prune(ctx, a.AdminID, plan)
}

func (s *AIAppService) UploadBridgeAttachment(ctx context.Context, command AIBridgeAttachmentCommand) (*dto.AIBridgeAttachment, error) {
	a, version, err := s.bridgeOwner(ctx, command.AdminID)
	if err != nil {
		return nil, err
	}
	if s.bridgeFiles == nil {
		return nil, common.ServerErr.WithMsg("电脑附件同步尚未配置。")
	}
	var result dto.AIBridgeAttachment
	err = s.bridge.Update(ctx, a.AdminID, func(st *do.AIBridgeState) error {
		now := time.Now()
		if err := s.pruneBridgeAttachments(ctx, st, a, now); err != nil {
			return err
		}
		file, err := s.domain.PrepareBridgeAttachment(st, a, version, command.ID, command.ThreadID, command.Name, command.MediaType, command.Data, now)
		if err != nil {
			return err
		}
		if err := s.bridgeFiles.Put(ctx, a.AdminID, file, command.Data); err != nil {
			return err
		}
		result = convert.AIBridgeAttachmentToDTO(file)
		return nil
	})
	return &result, aiStorageError(err)
}

func (s *AIAppService) DownloadBridgeAttachment(ctx context.Context, token, jobID, fileID, lease string) (do.AIBridgeAttachment, []byte, error) {
	if s.bridgeFiles == nil {
		return do.AIBridgeAttachment{}, nil, common.ServerErr.WithMsg("电脑附件同步尚未配置。")
	}
	var result do.AIBridgeAttachment
	var data []byte
	err := s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		file, err := s.domain.BridgeAttachmentForJob(st, a, jobID, fileID, lease, time.Now())
		if err != nil {
			return err
		}
		data, err = s.bridgeFiles.Read(ctx, a.AdminID, file)
		if errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
			return common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
		}
		if err != nil {
			return err
		}
		result = file
		return nil
	})
	return result, data, aiStorageError(err)
}
