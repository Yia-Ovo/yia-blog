package handler

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// DeviceCloudChatEvents 为配对终端推送同一云端聊天的增量，断流由客户端只读核对补齐。
func (h *AIHandler) DeviceCloudChatEvents(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var req dto.AICloudChatConversationQuery
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	token := bridgeToken(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
	sub, snapshot, err := h.app.SubscribeDeviceCloudChatStream(ctx, token, req.OriginLinkID, req.ID)
	cancel()
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	defer sub.Close()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-store, no-transform")
	c.Header("X-Accel-Buffering", "no")
	if writeAISSE(c, "snapshot", snapshot) != nil {
		return
	}
	checkAccess := func() error {
		checkCtx, checkCancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
		defer checkCancel()
		return h.app.CheckDeviceCloudChatStreamAccess(checkCtx, token, req.OriginLinkID, req.ID)
	}
	lastCheck := time.Now()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-sub.Done():
			return
		case event, ok := <-sub.Events():
			if !ok {
				return
			}
			if time.Since(lastCheck) >= 3*time.Second {
				if checkAccess() != nil {
					return
				}
				lastCheck = time.Now()
			}
			if writeAISSE(c, event.Type, event) != nil {
				return
			}
		case <-ticker.C:
			if checkAccess() != nil {
				return
			}
			lastCheck = time.Now()
			controller := http.NewResponseController(c.Writer)
			_ = controller.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if _, err := c.Writer.WriteString(": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
			_ = controller.SetWriteDeadline(time.Time{})
		}
	}
}
