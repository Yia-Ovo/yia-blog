package handler

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func (h *AIHandler) checkStreamAdmin(c *gin.Context, adminID uint64) error {
	if h.streamAdminAuth == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
	defer cancel()
	return h.streamAdminAuth(ctx, adminID, c.GetHeader(consts.AdminTokenKey))
}

func writeAISSE(c *gin.Context, eventType string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	controller := http.NewResponseController(c.Writer)
	_ = controller.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if _, err = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", eventType, encoded); err != nil {
		return err
	}
	c.Writer.Flush()
	_ = controller.SetWriteDeadline(time.Time{})
	return nil
}

// StreamEvents 为网页 AI 会话提供端到端 SSE 实时增量推送；禁用缓冲与压缩，并周期性复核管理员实时凭据。
func (h *AIHandler) StreamEvents(c *gin.Context) {
	var req dto.AIConversationReq
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	rawID, _ := c.Get(consts.AdminIDKey)
	adminID, _ := rawID.(uint64)
	if err := h.checkStreamAdmin(c, adminID); err != nil {
		aiWrite(c, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
	sub, snapshot, err := h.app.SubscribeConversationStream(ctx, adminID, req.ID)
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

	lastAuthCheck := time.Now()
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
			if time.Since(lastAuthCheck) >= 3*time.Second {
				if h.checkStreamAdmin(c, adminID) != nil {
					return
				}
				lastAuthCheck = time.Now()
			}
			if writeAISSE(c, event.Type, event) != nil {
				return
			}
		case <-ticker.C:
			lastAuthCheck = time.Now()
			if h.checkStreamAdmin(c, adminID) != nil {
				return
			}
			checkCtx, checkCancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
			accessErr := h.app.CheckConversationStreamAccess(checkCtx, adminID, req.ID)
			checkCancel()
			if accessErr != nil {
				return
			}
			controller := http.NewResponseController(c.Writer)
			_ = controller.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if _, err = c.Writer.WriteString(": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
			_ = controller.SetWriteDeadline(time.Time{})
		}
	}
}
