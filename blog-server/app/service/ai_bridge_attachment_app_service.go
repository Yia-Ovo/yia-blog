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
	if files != nil && s.previewCache == nil {
		s.previewCache = newBridgePreviewCache()
	}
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
		if s.previewCache != nil {
			s.previewCache.evictFile(a.AdminID, file.ID)
		}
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

// AIBridgeDeviceDownloadCommand 封装电脑端附件下载参数，可选 Offset/Limit 用于分片续传。
type AIBridgeDeviceDownloadCommand struct {
	Token, JobID, AttachmentID, Lease string
	Offset, Limit                     *int64
}

// AIBridgeAdminDownloadCommand 封装网页端超管下载原文件参数；AdminID 来自鉴权上下文。
type AIBridgeAdminDownloadCommand struct {
	AdminID                uint64
	ThreadID, AttachmentID string
	Offset, Limit          *int64
}

func (s *AIAppService) DownloadBridgeAttachment(ctx context.Context, token, jobID, fileID, lease string) (do.AIBridgeAttachment, []byte, error) {
	file, slice, err := s.DownloadBridgeAttachmentRange(ctx, AIBridgeDeviceDownloadCommand{
		Token: token, JobID: jobID, AttachmentID: fileID, Lease: lease,
	})
	return file, slice.Data, err
}

func (s *AIAppService) DownloadBridgeAttachmentRange(ctx context.Context, command AIBridgeDeviceDownloadCommand) (do.AIBridgeAttachment, do.AIBridgeAttachmentSlice, error) {
	if s.bridgeFiles == nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, common.ServerErr.WithMsg("电脑附件同步尚未配置。")
	}
	var file do.AIBridgeAttachment
	var adminID uint64
	err := s.bridgeDevice(ctx, command.Token, func(st *do.AIBridgeState, a do.AIAccess) error {
		var err error
		file, err = s.domain.BridgeAttachmentForJob(st, a, command.JobID, command.AttachmentID, command.Lease, time.Now())
		if err != nil {
			return err
		}
		adminID = a.AdminID
		return nil
	})
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	data, err := s.bridgeFiles.Read(ctx, adminID, file)
	if errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
	}
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	slice, err := s.domain.SliceBridgeAttachment(file, data, command.Offset, command.Limit)
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	return file, slice, nil
}

func (s *AIAppService) DownloadAdminBridgeAttachment(ctx context.Context, command AIBridgeAdminDownloadCommand) (do.AIBridgeAttachment, do.AIBridgeAttachmentSlice, error) {
	if _, _, err := s.bridgeOwner(ctx, command.AdminID); err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, err
	}
	if s.bridgeFiles == nil || s.imports == nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
	}
	imported, err := s.imports.Get(ctx, command.AdminID, command.ThreadID)
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	var file do.AIBridgeAttachment
	err = s.bridge.Update(ctx, command.AdminID, func(st *do.AIBridgeState) error {
		var err error
		file, err = s.domain.BridgeAttachmentForPreview(ctx, st, command.AdminID, imported, command.AttachmentID, time.Now())
		return err
	})
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	data, err := s.bridgeFiles.Read(ctx, command.AdminID, file)
	if errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
	}
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	slice, err := s.domain.SliceBridgeAttachment(file, data, command.Offset, command.Limit)
	if err != nil {
		return do.AIBridgeAttachment{}, do.AIBridgeAttachmentSlice{}, aiStorageError(err)
	}
	return file, slice, nil
}
