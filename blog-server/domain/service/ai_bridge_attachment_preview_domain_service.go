package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"time"
)

func bridgePreviewUnavailable() error {
	return common.ParamErr.WithMsg("附件不存在、已过期或暂不可预览。")
}

// BridgeAttachmentForPreview 重新核对现行所有者；已发送历史不依赖电脑在线或旧执行租约。
func (s *AIDomainService) BridgeAttachmentForPreview(ctx context.Context, st *do.AIBridgeState, adminID uint64, imported *do.AIImportedThread, fileID string, now time.Time) (do.AIBridgeAttachment, error) {
	a, _, err := s.BridgeAccess(ctx, adminID)
	if err != nil {
		return do.AIBridgeAttachment{}, err
	}
	if st == nil {
		return do.AIBridgeAttachment{}, common.PermissionErr
	}
	if err := s.AuthorizeBridge(st, a); err != nil {
		return do.AIBridgeAttachment{}, err
	}
	if err := s.ValidateImportedThread(imported, a, false); err != nil {
		return do.AIBridgeAttachment{}, err
	}
	if !aiIDPattern.MatchString(fileID) || len(st.Attachments) > consts.AIBridgeAttachmentMaxRecords || len(st.Jobs) > consts.AIBridgeMaxJobs {
		return do.AIBridgeAttachment{}, common.ParamErr
	}
	var found *do.AIBridgeAttachment
	for i := range st.Attachments {
		file := &st.Attachments[i]
		if file.ID != fileID {
			continue
		}
		if found != nil || !validBridgeAttachment(*file) || file.AdminID != a.AdminID || file.ThreadID != imported.ID || !aiIDPattern.MatchString(file.JobID) {
			return do.AIBridgeAttachment{}, common.PermissionErr
		}
		found = file
	}
	if found == nil || !found.ExpiresAt.After(now) {
		return do.AIBridgeAttachment{}, bridgePreviewUnavailable()
	}
	bound := false
	jobCount := 0
	for _, job := range st.Jobs {
		if job.ID != found.JobID {
			continue
		}
		jobCount++
		if jobCount > 1 || job.ThreadID != imported.ID || job.Executor == consts.AIBridgeExecutorAPI || len(job.Attachments) > consts.AIBridgeAttachmentMaxCount {
			return do.AIBridgeAttachment{}, common.PermissionErr
		}
		for _, file := range job.Attachments {
			if file.ID != fileID {
				continue
			}
			if bound || !sameBridgeAttachment(file, *found) || file.JobID != job.ID {
				return do.AIBridgeAttachment{}, common.PermissionErr
			}
			bound = true
		}
	}
	if !bound {
		return do.AIBridgeAttachment{}, common.PermissionErr
	}
	return *found, nil
}

// BridgeAttachmentImagePreview 只解码有界 PNG/JPEG；缩略图丢弃元数据，原图响应保留全部原字节。
func (s *AIDomainService) BridgeAttachmentImagePreview(ctx context.Context, file do.AIBridgeAttachment, data []byte, original bool) (do.AIBridgeAttachmentPreview, error) {
	if err := ctx.Err(); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	if !validBridgeAttachment(file) || file.Size != int64(len(data)) || len(data) > consts.AIBridgeAttachmentMaxBytes || (file.MediaType != "image/png" && file.MediaType != "image/jpeg") {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	hash := sha256.Sum256(data)
	if hex.EncodeToString(hash[:]) != file.SHA256 {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || "image/"+format != file.MediaType || config.Width <= 0 || config.Height <= 0 || config.Width > consts.AIBridgeAttachmentImageMaxEdge || config.Height > consts.AIBridgeAttachmentImageMaxEdge || int64(config.Width)*int64(config.Height) > consts.AIBridgeAttachmentImageMaxPixels {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	decoded, decodedFormat, err := image.Decode(bytes.NewReader(data))
	if err != nil || decodedFormat != format || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	if original {
		return do.AIBridgeAttachmentPreview{MediaType: file.MediaType, Data: data}, nil
	}
	width, height := config.Width, config.Height
	if width > consts.AIBridgeAttachmentThumbnailEdge || height > consts.AIBridgeAttachmentThumbnailEdge {
		if width >= height {
			height = max(1, height*consts.AIBridgeAttachmentThumbnailEdge/width)
			width = consts.AIBridgeAttachmentThumbnailEdge
		} else {
			width = max(1, width*consts.AIBridgeAttachmentThumbnailEdge/height)
			height = consts.AIBridgeAttachmentThumbnailEdge
		}
	}
	thumbnail := image.NewNRGBA(image.Rect(0, 0, width, height))
	bounds := decoded.Bounds()
	for y := 0; y < height; y++ {
		if err := ctx.Err(); err != nil {
			return do.AIBridgeAttachmentPreview{}, err
		}
		for x := 0; x < width; x++ {
			thumbnail.Set(x, y, decoded.At(bounds.Min.X+x*config.Width/width, bounds.Min.Y+y*config.Height/height))
		}
	}
	var output bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&output, thumbnail, &jpeg.Options{Quality: consts.AIBridgeAttachmentJPEGQuality})
	} else {
		err = png.Encode(&output, thumbnail)
	}
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	return do.AIBridgeAttachmentPreview{MediaType: file.MediaType, Data: output.Bytes()}, nil
}

func bridgeShortID(id string) string {
	hash := sha256.Sum256([]byte(id))
	return hex.EncodeToString(hash[:])[:16]
}

// bridgeLegacyAttachmentMessage 兼容完整 Bridge 协议文本，不能用同名文件、相近时间或问题片段猜关联。
func bridgeLegacyAttachmentMessage(message do.AIMessage, job do.AIBridgeJob) bool {
	prefix := strings.TrimLeft(job.Content+"\n\n手机附件已原样保存到电脑，可按本条问题使用下列文件：\n", " \t\r\n")
	if message.RequestID != "" || !strings.HasPrefix(message.Content, prefix) {
		return false
	}
	lines := strings.Split(strings.TrimPrefix(message.Content, prefix), "\n")
	if len(lines) != len(job.Attachments) {
		return false
	}
	root := ""
	for i, file := range job.Attachments {
		label := strings.NewReplacer("[", `\[`, "]", `\]`).Replace(file.Name)
		begin := "- [" + label + "](<"
		line := lines[i]
		if !strings.HasPrefix(line, begin) || !strings.HasSuffix(line, ">)") {
			return false
		}
		path := strings.TrimSuffix(strings.TrimPrefix(line, begin), ">)")
		suffix := "/.private/bridge-attachments/" + bridgeShortID(job.ID) + "/" + bridgeShortID(file.ID) + "/payload/" + file.Name
		if !strings.HasSuffix(path, suffix) {
			return false
		}
		base := strings.TrimSuffix(path, suffix)
		absolute := strings.HasPrefix(base, "/") || (len(base) > 2 && ((base[0] >= 'A' && base[0] <= 'Z') || (base[0] >= 'a' && base[0] <= 'z')) && base[1:3] == ":/")
		if !absolute || strings.ContainsAny(base, "<>\r\n") || (root != "" && root != base) {
			return false
		}
		root = base
	}
	return len(job.Attachments) > 0
}

// ImportedBridgeMessageAttachments 只将所有者同一原会话内的任务附件关联到唯一用户消息。
func (s *AIDomainService) ImportedBridgeMessageAttachments(ctx context.Context, st *do.AIBridgeState, adminID uint64, imported *do.AIImportedThread, messages []do.AIMessage) (map[string]do.AIBridgeMessageAttachments, error) {
	a, _, err := s.BridgeAccess(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, common.PermissionErr
	}
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	if err := s.ValidateImportedThread(imported, a, true); err != nil {
		return nil, err
	}
	if len(st.Jobs) > consts.AIBridgeMaxJobs {
		return nil, common.ServerErr
	}
	result := map[string]do.AIBridgeMessageAttachments{}
	for _, job := range st.Jobs {
		if job.ThreadID != imported.ID || job.Executor == consts.AIBridgeExecutorAPI || len(job.Attachments) == 0 {
			continue
		}
		if !aiIDPattern.MatchString(job.ID) || len(job.Attachments) > consts.AIBridgeAttachmentMaxCount {
			return nil, common.PermissionErr
		}
		seen := map[string]bool{}
		for _, file := range job.Attachments {
			if !validBridgeAttachment(file) || file.AdminID != adminID || file.ThreadID != imported.ID || file.JobID != job.ID || seen[file.ID] {
				return nil, common.PermissionErr
			}
			seen[file.ID] = true
		}
		matchID := ""
		count := 0
		// 在完整历史中检查唯一性，分页不能把重复的协议文本变成唯一关联。
		for _, message := range imported.Messages {
			if message.Role == consts.AIRoleUser && (message.RequestID == job.ID || bridgeLegacyAttachmentMessage(message, job)) {
				matchID = message.ID
				count++
			}
		}
		if count != 1 {
			continue
		}
		for _, message := range messages {
			if message.ID == matchID {
				if _, exists := result[matchID]; exists {
					return nil, common.PermissionErr
				}
				result[matchID] = do.AIBridgeMessageAttachments{RequestID: job.ID, Attachments: append([]do.AIBridgeAttachment(nil), job.Attachments...)}
				break
			}
		}
	}
	return result, nil
}
