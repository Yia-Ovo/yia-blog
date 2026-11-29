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

// AIBridgeAttachmentPreviewCommand 的 AdminID 来自管理员鉴权上下文，原会话和附件归属由 Domain 验证。
type AIBridgeAttachmentPreviewCommand struct {
	AdminID                uint64
	ThreadID, AttachmentID string
	Original               bool
}

func (s *AIAppService) PreviewBridgeAttachment(ctx context.Context, command AIBridgeAttachmentPreviewCommand) (do.AIBridgeAttachmentPreview, error) {
	if _, _, err := s.bridgeOwner(ctx, command.AdminID); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	if s.bridgeFiles == nil || s.imports == nil {
		return do.AIBridgeAttachmentPreview{}, common.ParamErr.WithMsg("附件不存在、已过期或暂不可预览。")
	}
	imported, err := s.imports.Get(ctx, command.AdminID, command.ThreadID)
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	var file do.AIBridgeAttachment
	err = s.bridge.Update(ctx, command.AdminID, func(st *do.AIBridgeState) error {
		var err error
		file, err = s.domain.BridgeAttachmentForPreview(ctx, st, command.AdminID, imported, command.AttachmentID, time.Now())
		return err
	})
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	data, err := s.bridgeFiles.Read(ctx, command.AdminID, file)
	if errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
		return do.AIBridgeAttachmentPreview{}, common.ParamErr.WithMsg("附件不存在、已过期或暂不可预览。")
	}
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	preview, err := s.domain.BridgeAttachmentImagePreview(ctx, file, data, command.Original)
	return preview, aiStorageError(err)
}

func (s *AIAppService) importedBridgeAttachments(ctx context.Context, imported *do.AIImportedThread, messages []do.AIMessage, output []dto.AIMessage) error {
	for i, message := range messages {
		output[i].ClientRequestID = message.RequestID
	}
	if s.bridge == nil {
		return nil
	}
	var associations map[string]do.AIBridgeMessageAttachments
	err := s.bridge.Update(ctx, imported.AdminID, func(st *do.AIBridgeState) error {
		var err error
		associations, err = s.domain.ImportedBridgeMessageAttachments(ctx, st, imported.AdminID, imported, messages)
		return err
	})
	if err != nil {
		return aiStorageError(err)
	}
	for i, message := range messages {
		association, found := associations[message.ID]
		if !found {
			continue
		}
		output[i].ClientRequestID = association.RequestID
		for _, file := range association.Attachments {
			output[i].BridgeAttachments = append(output[i].BridgeAttachments, convert.AIBridgeAttachmentToDTO(file))
		}
	}
	return nil
}
