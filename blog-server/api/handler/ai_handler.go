package handler

import (
	"blog-server/api/convert"
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"blog-server/domain/do"
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

type AIHandler struct {
	app             *service.AIAppService
	streamAdminAuth func(context.Context, uint64, string) error
}

func NewAIHandler(app *service.AIAppService) *AIHandler { return &AIHandler{app: app} }

// ConfigureStreamAdminAuth 由 Router 注入管理员实时流只读鉴权函数，不在 Handler 实现权限规则。
func (h *AIHandler) ConfigureStreamAdminAuth(check func(context.Context, uint64, string) error) {
	h.streamAdminAuth = check
}

func aiRequest(c *gin.Context) (context.Context, context.CancelFunc, uint64) {
	return aiSizedRequest(c, 32<<10)
}

func aiSizedRequest(c *gin.Context, maxBytes int64) (context.Context, context.CancelFunc, uint64) {
	c.Header("Cache-Control", "private, no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIRequestTimeout)
	id, _ := c.Get(consts.AdminIDKey)
	adminID, _ := id.(uint64)
	return ctx, cancel, adminID
}
func aiWrite(c *gin.Context, data any, err error) {
	if err == nil {
		response.WriteResp(c, convert.AIResultToDTO(data), common.OK)
		return
	}
	errno, ok := err.(common.Errno)
	if !ok {
		errno = common.ServerErr
	}
	response.WriteResp(c, nil, errno)
}
func (h *AIHandler) Overview(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	data, err := h.app.Overview(ctx, id)
	aiWrite(c, data, err)
}
func (h *AIHandler) Conversation(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIConversationReq
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	data, err := h.app.Conversation(ctx, id, req.ID)
	aiWrite(c, data, err)
}
func (h *AIHandler) Send(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, consts.AISendMaxBytes)
	defer cancel()
	var req dto.AISendReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AISendCommand{OriginLinkID: req.OriginLinkID, ForkSnapshotID: req.ForkSnapshotID, ForkNotes: req.ForkNotes, AdminID: id, ConversationID: req.ConversationID, RequestID: req.RequestID, Content: req.Content, ContextMode: req.ContextMode, ModelKey: req.ModelKey, ImportID: req.ImportID, SharedRecordID: req.SharedRecordID, WebSearch: req.WebSearch}
	cmd.StudyID = req.StudyID
	for _, a := range req.Attachments {
		cmd.Attachments = append(cmd.Attachments, do.AIAttachment{Name: a.Name, MediaType: a.MediaType, Data: a.Data})
	}
	data, err := h.app.Send(ctx, cmd)
	aiWrite(c, data, err)
}
func (h *AIHandler) SetMemory(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIMemoryReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, nil, h.app.SetMemory(ctx, id, req.Memory, req.ContextMode))
}
func (h *AIHandler) DeleteConversation(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIConversationReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, nil, h.app.DeleteConversation(ctx, id, req.ID))
}

func (h *AIHandler) ImportedThreads(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	data, err := h.app.ImportedThreads(ctx, id)
	aiWrite(c, data, err)
}

func (h *AIHandler) ImportedThread(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIImportReq
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	data, err := h.app.ImportedThread(ctx, id, req.ID, req.Before)
	aiWrite(c, data, err)
}

func (h *AIHandler) SyncImportedThread(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, consts.AIImportMaxBytes)
	defer cancel()
	var req dto.AISyncImportReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value := do.AIImportedThread{AdminID: id, ID: req.ID, Title: req.Title, Workspace: req.Workspace, UpdatedAt: req.UpdatedAt, Archived: req.Archived, CatalogUpdatedAt: req.CatalogUpdatedAt}
	for _, m := range req.Messages {
		value.Messages = append(value.Messages, do.AIMessage{ID: m.ID, RequestID: m.ClientRequestID, Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
	}
	aiWrite(c, nil, h.app.SyncImportedThread(ctx, value))
}
