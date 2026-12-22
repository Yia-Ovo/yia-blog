package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"github.com/gin-gonic/gin"
	"io"
	"strings"
)

func (h *AIHandler) Bridge(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	v, e := h.app.Bridge(ctx, id)
	aiWrite(c, v, e)
}
func (h *AIHandler) PairBridge(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	v, e := h.app.PairBridge(ctx, id)
	aiWrite(c, v, e)
}
func (h *AIHandler) RevokeBridge(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	aiWrite(c, nil, h.app.RevokeBridge(ctx, id))
}

// ReviewBridge 只绑定记录编号，身份取自管理员鉴权。
func (h *AIHandler) ReviewBridge(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AIBridgeReviewReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.ReviewBridge(ctx, service.AIBridgeReviewCommand{AdminID: id, JobID: req.ID})
	aiWrite(c, value, err)
}

func (h *AIHandler) SendBridge(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, 32<<10)
	defer cancel()
	var req dto.AIBridgeSendReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	v, e := h.app.SendBridgeCommand(ctx, service.AIBridgeSendCommand{
		AdminID:       id,
		RequestID:     req.ID,
		ThreadID:      req.ThreadID,
		Content:       req.Content,
		AttachmentIDs: req.AttachmentIDs,
		WebSearch:     req.WebSearch,
	})
	aiWrite(c, v, e)
}

func (h *AIHandler) RegisterBridge(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AIBridgeRegisterReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	v, e := h.app.RegisterBridge(ctx, req.Code, req.Name)
	aiWrite(c, v, e)
}

func bridgeToken(c *gin.Context) string {
	return strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
}
func (h *AIHandler) BridgeHeartbeat(c *gin.Context) {
	ctx, cancel, _ := aiRequest(c)
	defer cancel()
	var request dto.AIBridgeClientReq
	if err := c.ShouldBindJSON(&request); err != nil && err != io.EOF {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, dto.AIBridgeCapabilities{OfflineHistory: true, ArchiveCatalog: true, ConcurrentJobs: true, ChunkedAttachments: true}, h.app.BridgeHeartbeat(ctx, bridgeToken(c), request.SupportsAttachments))
}

func (h *AIHandler) BridgeOfflineHistory(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AIBridgeOfflineHistoryReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	v, err := h.app.BridgeOfflineHistory(ctx, bridgeToken(c), req.ThreadID)
	aiWrite(c, v, err)
}
func (h *AIHandler) ClaimBridge(c *gin.Context) {
	ctx, cancel, _ := aiRequest(c)
	defer cancel()
	var request dto.AIBridgeClientReq
	if err := c.ShouldBindJSON(&request); err != nil && err != io.EOF {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AIBridgeClaimCommand{SupportsAttachments: request.SupportsAttachments, ConcurrentJobs: request.ConcurrentJobs, SkipThreadIDs: request.SkipThreadIDs}
	for _, item := range request.ActiveJobs {
		cmd.ActiveJobs = append(cmd.ActiveJobs, do.AIBridgeHeldJob{ID: item.ID, Lease: item.Lease})
	}
	v, e := h.app.ClaimBridgeScheduled(ctx, bridgeToken(c), cmd)
	aiWrite(c, v, e)
}
func (h *AIHandler) ReportBridge(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 8192)
	defer cancel()
	var r dto.AIBridgeReportReq
	if c.ShouldBindJSON(&r) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, nil, h.app.ReportBridge(ctx, bridgeToken(c), service.AIBridgeReportCommand{ID: r.ID, Lease: r.Lease, Phase: r.Phase, TurnID: r.TurnID, Message: r.Message}))
}
func (h *AIHandler) SyncBridgeThread(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, consts.AIImportMaxBytes)
	defer cancel()
	var r dto.AISyncImportReq
	if c.ShouldBindJSON(&r) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	v := do.AIImportedThread{ID: r.ID, Title: r.Title, Workspace: r.Workspace, UpdatedAt: r.UpdatedAt, Archived: r.Archived, CatalogUpdatedAt: r.CatalogUpdatedAt}
	for _, m := range r.Messages {
		v.Messages = append(v.Messages, do.AIMessage{ID: m.ID, RequestID: m.ClientRequestID, Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
	}
	aiWrite(c, nil, h.app.SyncBridgeThread(ctx, bridgeToken(c), v))
}

func (h *AIHandler) SyncBridgeCatalog(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 32<<10)
	defer cancel()
	var req dto.AIBridgeCatalogReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	entries := make([]do.AIImportCatalogEntry, 0, len(req.Entries))
	for _, entry := range req.Entries {
		entries = append(entries, do.AIImportCatalogEntry{ID: entry.ID, Archived: *entry.Archived})
	}
	aiWrite(c, nil, h.app.SyncBridgeCatalog(ctx, bridgeToken(c), entries, req.ObservedAt))
}
