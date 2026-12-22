package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
)

import "github.com/gin-gonic/gin"

func bridgeFileRequest(c *gin.Context, maxBytes int64) (context.Context, context.CancelFunc, uint64) {
	c.Header("Cache-Control", "private, no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIBridgeAttachmentRequestTimeout)
	id, _ := c.Get(consts.AdminIDKey)
	adminID, _ := id.(uint64)
	return ctx, cancel, adminID
}

func (h *AIHandler) UploadBridgeAttachment(c *gin.Context) {
	ctx, cancel, id := bridgeFileRequest(c, consts.AIBridgeAttachmentBodyMaxBytes)
	defer cancel()
	reader, err := c.Request.MultipartReader()
	if err != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	command := service.AIBridgeAttachmentCommand{AdminID: id}
	seen := map[string]bool{}
	for count := 0; ; count++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || count >= 3 {
			aiWrite(c, nil, common.ParamErr)
			return
		}
		name := part.FormName()
		if seen[name] || (name != "id" && name != "thread_id" && name != "file") {
			part.Close()
			aiWrite(c, nil, common.ParamErr)
			return
		}
		seen[name] = true
		if name == "file" {
			_, parameters, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if err != nil || parameters["filename"] == "" {
				part.Close()
				aiWrite(c, nil, common.ParamErr)
				return
			}
			command.Name = parameters["filename"]
			command.MediaType = part.Header.Get("Content-Type")
			command.Data, err = io.ReadAll(io.LimitReader(part, consts.AIBridgeAttachmentMaxBytes+1))
			part.Close()
			if err != nil || len(command.Data) > consts.AIBridgeAttachmentMaxBytes {
				aiWrite(c, nil, common.ParamErr.WithMsg("每个文件最多 5 MB。"))
				return
			}
		} else {
			if part.FileName() != "" {
				part.Close()
				aiWrite(c, nil, common.ParamErr)
				return
			}
			value, err := io.ReadAll(io.LimitReader(part, 65))
			part.Close()
			if err != nil || len(value) > 64 {
				aiWrite(c, nil, common.ParamErr)
				return
			}
			if name == "id" {
				command.ID = string(value)
			} else {
				command.ThreadID = string(value)
			}
		}
	}
	if !seen["id"] || !seen["thread_id"] || !seen["file"] {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.UploadBridgeAttachment(ctx, command)
	aiWrite(c, value, err)
}

func writeBridgeAttachmentSlice(c *gin.Context, name, sha256 string, offset, total int64, data []byte) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Content-SHA256", sha256)
	c.Header("X-Attachment-Offset", strconv.FormatInt(offset, 10))
	c.Header("X-Attachment-Size", strconv.FormatInt(total, 10))
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Data(http.StatusOK, "application/octet-stream", data)
}

func (h *AIHandler) DownloadBridgeAttachment(c *gin.Context) {
	ctx, cancel, _ := bridgeFileRequest(c, 4096)
	defer cancel()
	var request dto.AIBridgeAttachmentReq
	if c.ShouldBindJSON(&request) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	file, slice, err := h.app.DownloadBridgeAttachmentRange(ctx, service.AIBridgeDeviceDownloadCommand{
		Token:        bridgeToken(c),
		JobID:        request.JobID,
		AttachmentID: request.AttachmentID,
		Lease:        request.Lease,
		Offset:       request.Offset,
		Limit:        request.Limit,
	})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	writeBridgeAttachmentSlice(c, file.Name, file.SHA256, slice.Offset, slice.Total, slice.Data)
}

func (h *AIHandler) DownloadAdminBridgeAttachment(c *gin.Context) {
	ctx, cancel, id := bridgeFileRequest(c, 4096)
	defer cancel()
	var request dto.AIBridgeAttachmentDownloadReq
	if c.ShouldBindJSON(&request) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	file, slice, err := h.app.DownloadAdminBridgeAttachment(ctx, service.AIBridgeAdminDownloadCommand{
		AdminID:      id,
		ThreadID:     request.ThreadID,
		AttachmentID: request.AttachmentID,
		Offset:       request.Offset,
		Limit:        request.Limit,
	})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	writeBridgeAttachmentSlice(c, file.Name, file.SHA256, slice.Offset, slice.Total, slice.Data)
}
