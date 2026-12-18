package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// ConfigureRealtimeAdminAuth 由 Router 注入既有管理员通道的只读鉴权，不在 Handler 实现权限规则。
func (h *AIProjectLinkHandler) ConfigureRealtimeAdminAuth(check func(context.Context, uint64, string) error) {
	h.realtimeAdminAuth = check
}

func (h *AIProjectLinkHandler) checkRealtimeAdmin(c *gin.Context, adminID uint64) error {
	if h.realtimeAdminAuth == nil {
		return common.ServerErr
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
	defer cancel()
	return h.realtimeAdminAuth(ctx, adminID, c.GetHeader(consts.AdminTokenKey))
}

func (h *AIProjectLinkHandler) DecideApproval(c *gin.Context) {
	ctx, cancel, id := projectLinkRequest(c, 8192)
	defer cancel()
	var req dto.AIProjectLinkApprovalReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	approval, err := h.app.DecideApproval(ctx, service.AIProjectLinkApprovalCommand{AdminID: id, LinkID: req.LinkID, ApprovalID: req.ApprovalID, Decision: req.Decision, Reason: req.Reason})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, convert.AIProjectLinkApprovalToDTO(*approval), nil)
}

func realtimeSnapshotDTO(snapshot *service.AIProjectLinkRealtimeSnapshot) dto.AIProjectLinkRealtimeSnapshot {
	result := dto.AIProjectLinkRealtimeSnapshot{Link: convert.AIProjectLinkToDTO(snapshot.Link, time.Now()), PendingApprovals: []dto.AIProjectLinkApprovalView{}}
	for _, a := range snapshot.PendingApprovals {
		result.PendingApprovals = append(result.PendingApprovals, convert.AIProjectLinkApprovalToDTO(a))
	}
	return result
}

func writeProjectLinkSSE(c *gin.Context, typ string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	controller := http.NewResponseController(c.Writer)
	_ = controller.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if _, err = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", typ, encoded); err != nil {
		return err
	}
	c.Writer.Flush()
	_ = controller.SetWriteDeadline(time.Time{})
	return nil
}

// Events 的长期连接使用请求生命周期，每次鉴权和快照读取使用独立短超时。
func (h *AIProjectLinkHandler) Events(c *gin.Context) {
	var req dto.AIProjectLinkDetailReq
	if c.ShouldBindQuery(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	rawID, _ := c.Get(consts.AdminIDKey)
	adminID, _ := rawID.(uint64)
	if err := h.checkRealtimeAdmin(c, adminID); err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
	session, snapshot, err := h.app.SubscribeRealtime(ctx, adminID, req.LinkID)
	cancel()
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	defer session.Close()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-store, no-transform")
	c.Header("X-Accel-Buffering", "no")
	if writeProjectLinkSSE(c, "snapshot", realtimeSnapshotDTO(snapshot)) != nil {
		return
	}
	lastAdminCheck := time.Now()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-session.Done():
			return
		case event, ok := <-session.Events():
			if !ok {
				return
			}
			if event.Type != "stream_delta" || time.Since(lastAdminCheck) >= h.app.RealtimeRecheckInterval() {
				if h.checkRealtimeAdmin(c, adminID) != nil {
					return
				}
				lastAdminCheck = time.Now()
			}
			if !ok || writeProjectLinkSSE(c, event.Type, event) != nil {
				return
			}
		case <-ticker.C:
			lastAdminCheck = time.Now()
			if h.checkRealtimeAdmin(c, adminID) != nil {
				return
			}
			ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
			_, err := h.app.RealtimeSnapshot(ctx, adminID, req.LinkID)
			cancel()
			if err != nil {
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

type projectLinkWSIncoming struct {
	opcode  byte
	payload []byte
	err     error
}

func decodeProjectLinkRealtimeFrame(payload []byte, event *do.ProjectLinkRealtimeEvent) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(event); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return common.ParamErr
	}
	return nil
}

// DeviceWebSocket 只处理升级与帧协议；身份、审批和状态规则统一交给 App/Domain。
func (h *AIProjectLinkHandler) DeviceWebSocket(c *gin.Context) {
	var req dto.AIProjectLinkRealtimeReq
	if c.ShouldBindQuery(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	if err := validateProjectLinkWebSocket(c); err != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AIProjectLinkRealtimeDeviceCommand{Token: projectLinkDeviceToken(c), LinkID: req.LinkID, InstanceID: req.InstanceID, SwitchEpoch: req.SwitchEpoch}
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
	session, err := h.app.OpenDeviceRealtime(ctx, cmd)
	cancel()
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	defer session.Close()
	ws, err := upgradeProjectLinkWebSocket(c)
	if err != nil {
		return
	}
	defer ws.Close()
	receive := h.app.NewRealtimeReceiver(cmd, session)
	readCtx, stop := context.WithCancel(c.Request.Context())
	defer stop()
	incoming := make(chan projectLinkWSIncoming, 8)
	go func() {
		for {
			op, payload, e := ws.ReadFrame()
			select {
			case incoming <- projectLinkWSIncoming{op, payload, e}:
			case <-readCtx.Done():
				return
			}
			if e != nil || op == 8 {
				return
			}
		}
	}()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-session.Done():
			_ = ws.WriteFrame(8, []byte{3, 233})
			return
		case event, ok := <-session.Events():
			if !ok {
				return
			}
			ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
			checkErr := h.app.CheckDeviceRealtime(ctx, cmd)
			cancel()
			if checkErr != nil {
				_ = ws.WriteFrame(8, []byte{3, 240})
				return
			}
			payload, e := json.Marshal(event)
			if e != nil || ws.WriteFrame(1, payload) != nil {
				return
			}
		case frame := <-incoming:
			if frame.err != nil {
				_ = ws.WriteFrame(8, []byte{3, 234})
				return
			}
			switch frame.opcode {
			case 8:
				_ = ws.WriteFrame(8, frame.payload)
				return
			case 9:
				if ws.WriteFrame(10, frame.payload) != nil {
					return
				}
			case 10: // 传输 Pong 不改写业务状态。
			case 1:
				var event do.ProjectLinkRealtimeEvent
				if err := decodeProjectLinkRealtimeFrame(frame.payload, &event); err != nil {
					_ = ws.WriteFrame(8, []byte{3, 240})
					return
				}
				ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
				err := receive(ctx, event)
				cancel()
				if err != nil {
					_ = ws.WriteFrame(8, []byte{3, 240})
					return
				}
			}
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
			err := h.app.CheckDeviceRealtime(ctx, cmd)
			cancel()
			if err != nil {
				_ = ws.WriteFrame(8, []byte{3, 240})
				return
			}
			if ws.WriteFrame(9, nil) != nil {
				return
			}
		}
	}
}
