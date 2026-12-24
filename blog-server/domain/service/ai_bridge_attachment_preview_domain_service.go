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
	if err := s.ActiveImportedThread(imported, a, false); err != nil {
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

// ResolveBridgeAttachmentPreviewVariant 归一化预览档位；空值完全兼容旧版 Original 布尔参数。
func (s *AIDomainService) ResolveBridgeAttachmentPreviewVariant(variant string, original bool) (string, error) {
	switch variant {
	case "":
		if original {
			return consts.AIBridgeAttachmentPreviewOriginal, nil
		}
		return consts.AIBridgeAttachmentPreviewThumb, nil
	case consts.AIBridgeAttachmentPreviewThumb, consts.AIBridgeAttachmentPreviewDisplay, consts.AIBridgeAttachmentPreviewOriginal:
		return variant, nil
	default:
		return "", common.ParamErr
	}
}

// BridgeAttachmentImagePreview 只解码有界 PNG/JPEG；缩略图丢弃元数据，原图响应保留全部原字节。
func (s *AIDomainService) BridgeAttachmentImagePreview(ctx context.Context, file do.AIBridgeAttachment, data []byte, original bool) (do.AIBridgeAttachmentPreview, error) {
	variant := consts.AIBridgeAttachmentPreviewThumb
	if original {
		variant = consts.AIBridgeAttachmentPreviewOriginal
	}
	return s.BridgeAttachmentImagePreviewVariant(ctx, file, data, variant)
}

// BridgeAttachmentOriginalPreviewValidated 供已通过同进程完整像素解码校验的 SHA-256 复用，仍严格核对长度与摘要。
func (s *AIDomainService) BridgeAttachmentOriginalPreviewValidated(ctx context.Context, file do.AIBridgeAttachment, data []byte) (do.AIBridgeAttachmentPreview, error) {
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
	return do.AIBridgeAttachmentPreview{MediaType: file.MediaType, Data: data}, nil
}

// BridgeAttachmentImagePreviewVariant 生成 thumb / display / original 三档预览；
// display 档将长边收敛至 1600px 且不透明截屏自动转高质量 JPEG，兼顾清晰度与小带宽秒开。
func (s *AIDomainService) BridgeAttachmentImagePreviewVariant(ctx context.Context, file do.AIBridgeAttachment, data []byte, variant string) (do.AIBridgeAttachmentPreview, error) {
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
	if variant == consts.AIBridgeAttachmentPreviewOriginal {
		return do.AIBridgeAttachmentPreview{MediaType: file.MediaType, Data: data}, nil
	}
	maxEdge := consts.AIBridgeAttachmentThumbnailEdge
	if variant == consts.AIBridgeAttachmentPreviewDisplay {
		maxEdge = consts.AIBridgeAttachmentDisplayEdge
	}
	width, height := scaleImageBounds(config.Width, config.Height, maxEdge)
	var target image.Image = decoded
	if width != config.Width || height != config.Height {
		resized, err := resizeImageBilinear(ctx, decoded, width, height)
		if err != nil {
			return do.AIBridgeAttachmentPreview{}, err
		}
		target = resized
	}
	var output bytes.Buffer
	mediaType := file.MediaType
	if variant == consts.AIBridgeAttachmentPreviewDisplay && (format == "jpeg" || imageIsOpaque(target)) {
		mediaType = "image/jpeg"
		err = jpeg.Encode(&output, target, &jpeg.Options{Quality: consts.AIBridgeAttachmentDisplayJPEGQuality})
	} else if format == "jpeg" {
		err = jpeg.Encode(&output, target, &jpeg.Options{Quality: consts.AIBridgeAttachmentJPEGQuality})
	} else {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err = enc.Encode(&output, target)
	}
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, bridgePreviewUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	if variant == consts.AIBridgeAttachmentPreviewDisplay && output.Len() >= len(data) {
		return do.AIBridgeAttachmentPreview{MediaType: file.MediaType, Data: data}, nil
	}
	return do.AIBridgeAttachmentPreview{MediaType: mediaType, Data: output.Bytes()}, nil
}

func scaleImageBounds(width, height, maxEdge int) (int, int) {
	if width <= maxEdge && height <= maxEdge {
		return width, height
	}
	if width >= height {
		return maxEdge, max(1, height*maxEdge/width)
	}
	return max(1, width*maxEdge/height), maxEdge
}

func imageIsOpaque(img image.Image) bool {
	type opaquer interface{ Opaque() bool }
	if o, ok := img.(opaquer); ok {
		return o.Opaque()
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a != 0xffff {
				return false
			}
		}
	}
	return true
}

func samplePixelRGBA8(src image.Image, x, y int) (uint32, uint32, uint32, uint32) {
	switch img := src.(type) {
	case *image.NRGBA:
		off := img.PixOffset(x, y)
		p := img.Pix[off : off+4]
		return uint32(p[0]), uint32(p[1]), uint32(p[2]), uint32(p[3])
	case *image.RGBA:
		off := img.PixOffset(x, y)
		p := img.Pix[off : off+4]
		return uint32(p[0]), uint32(p[1]), uint32(p[2]), uint32(p[3])
	case *image.YCbCr:
		r, g, b, a := img.YCbCrAt(x, y).RGBA()
		return r >> 8, g >> 8, b >> 8, a >> 8
	default:
		r, g, b, a := src.At(x, y).RGBA()
		return r >> 8, g >> 8, b >> 8, a >> 8
	}
}

// resizeImageBilinear 使用定点双线性插值快速缩放，截屏文字更平滑且避免接口装箱开销。
func resizeImageBilinear(ctx context.Context, src image.Image, dstW, dstH int) (*image.NRGBA, error) {
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	maxX, maxY := srcW-1, srcH-1
	for y := 0; y < dstH; y++ {
		if y&31 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		fy := (y*srcH*256 + (srcH*128)/max(1, dstH)) / max(1, dstH)
		if dstH == 1 {
			fy = 0
		}
		sy0 := fy >> 8
		wy := uint32(fy & 255)
		if sy0 >= maxY {
			sy0 = maxY
			wy = 0
		}
		sy1 := min(maxY, sy0+1)
		iwy := 256 - wy
		rowOff := y * dst.Stride
		for x := 0; x < dstW; x++ {
			fx := (x*srcW*256 + (srcW*128)/max(1, dstW)) / max(1, dstW)
			if dstW == 1 {
				fx = 0
			}
			sx0 := fx >> 8
			wx := uint32(fx & 255)
			if sx0 >= maxX {
				sx0 = maxX
				wx = 0
			}
			sx1 := min(maxX, sx0+1)
			iwx := 256 - wx

			r00, g00, b00, a00 := samplePixelRGBA8(src, bounds.Min.X+sx0, bounds.Min.Y+sy0)
			r10, g10, b10, a10 := samplePixelRGBA8(src, bounds.Min.X+sx1, bounds.Min.Y+sy0)
			r01, g01, b01, a01 := samplePixelRGBA8(src, bounds.Min.X+sx0, bounds.Min.Y+sy1)
			r11, g11, b11, a11 := samplePixelRGBA8(src, bounds.Min.X+sx1, bounds.Min.Y+sy1)

			w00 := iwx * iwy
			w10 := wx * iwy
			w01 := iwx * wy
			w11 := wx * wy

			off := rowOff + x*4
			dst.Pix[off] = uint8((r00*w00 + r10*w10 + r01*w01 + r11*w11 + 32768) >> 16)
			dst.Pix[off+1] = uint8((g00*w00 + g10*w10 + g01*w01 + g11*w11 + 32768) >> 16)
			dst.Pix[off+2] = uint8((b00*w00 + b10*w10 + b01*w01 + b11*w11 + 32768) >> 16)
			dst.Pix[off+3] = uint8((a00*w00 + a10*w10 + a01*w01 + a11*w11 + 32768) >> 16)
		}
	}
	return dst, nil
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
	if err := s.ActiveImportedThread(imported, a, true); err != nil {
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
