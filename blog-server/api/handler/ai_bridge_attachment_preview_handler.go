package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *AIHandler) PreviewBridgeAttachment(c *gin.Context) {
	ctx, cancel, id := bridgeFileRequest(c, 4096)
	defer cancel()
	var request dto.AIBridgeAttachmentPreviewReq
	if c.ShouldBindJSON(&request) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	preview, err := h.app.PreviewBridgeAttachment(ctx, service.AIBridgeAttachmentPreviewCommand{AdminID: id, ThreadID: request.ThreadID, AttachmentID: request.AttachmentID, Original: request.Original, Variant: request.Variant})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": "preview"}))
	c.Data(http.StatusOK, preview.MediaType, preview.Data)
}
