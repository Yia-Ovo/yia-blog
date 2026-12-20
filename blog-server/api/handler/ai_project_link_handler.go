package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AIProjectLinkHandler 仅处理项目双端互通与 Sol 接力的 HTTP 协议绑定、超时控制与响应输出。
type AIProjectLinkHandler struct {
	app               *service.AIProjectLinkAppService
	realtimeAdminAuth func(context.Context, uint64, string) error
}

func NewAIProjectLinkHandler(app *service.AIProjectLinkAppService) *AIProjectLinkHandler {
	return &AIProjectLinkHandler{app: app}
}

func projectLinkRequest(c *gin.Context, maxBytes int64) (context.Context, context.CancelFunc, uint64) {
	c.Header("Cache-Control", "private, no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	ctx, cancel := context.WithTimeout(c.Request.Context(), consts.AIProjectLinkRequestTimeout)
	id, _ := c.Get(consts.AdminIDKey)
	adminID, _ := id.(uint64)
	return ctx, cancel, adminID
}

func projectLinkDeviceToken(c *gin.Context) string {
	return strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
}

func projectLinkWrite(c *gin.Context, data any, err error) {
	if err == nil {
		response.WriteResp(c, data, common.OK)
		return
	}
	// 严格使用双值安全断言，避免非 common.Errno 导致 panic。
	errno, ok := err.(common.Errno)
	if !ok {
		errno = common.ServerErr
	}
	response.WriteResp(c, nil, errno)
}

// ---- Admin 端 6 条路由 ----

func (h *AIProjectLinkHandler) List(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	links, err := h.app.ListLinks(ctx, service.AIProjectLinkListCommand{AdminID: adminID})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	now := time.Now()
	views := make([]dto.AIProjectLinkView, 0, len(links))
	for _, link := range links {
		views = append(views, convert.AIProjectLinkToDTO(link, now))
	}
	projectLinkWrite(c, &dto.AIProjectLinkListResp{Links: views}, nil)
}

func (h *AIProjectLinkHandler) Detail(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkDetailReq
	if c.ShouldBindQuery(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	detail, err := h.app.GetLinkDetail(ctx, service.AIProjectLinkDetailCommand{AdminID: adminID, LinkID: req.LinkID})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, convert.AIProjectLinkDetailToDTO(detail, time.Now()), nil)
}

func (h *AIProjectLinkHandler) AdminDisable(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkAdminDisableReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	link, err := h.app.DisableLinkByAdmin(ctx, service.AIProjectLinkAdminDisableCommand{AdminID: adminID, LinkID: req.LinkID})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkToDTO(*link, time.Now())
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) AdminDelete(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkAdminDeleteReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	if err := h.app.DeleteLinkByAdmin(ctx, service.AIProjectLinkAdminDeleteCommand{AdminID: adminID, LinkID: req.LinkID}); err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, &dto.AIProjectLinkAdminDeleteResp{Deleted: true}, nil)
}

func (h *AIProjectLinkHandler) Send(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 32<<10)
	defer cancel()
	var req dto.AIProjectLinkSendReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	input, err := h.app.SendMobileInput(ctx, service.AIProjectLinkSendCommand{
		AdminID:       adminID,
		LinkID:        req.LinkID,
		RequestID:     req.RequestID,
		Content:       req.Content,
		AttachmentIDs: req.AttachmentIDs,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkInputToDTO(*input)
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) Review(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkReviewReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	input, err := h.app.ReviewUncertainInput(ctx, service.AIProjectLinkReviewCommand{
		AdminID:   adminID,
		LinkID:    req.LinkID,
		RequestID: req.RequestID,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkInputToDTO(*input)
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) HandoffSol(c *gin.Context) {
	ctx, cancel, adminID := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkHandoffSolReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	handoff, err := h.app.RequestHandoffToSol(ctx, service.AIProjectLinkHandoffSolCommand{
		AdminID:            adminID,
		LinkID:             req.LinkID,
		TriggerReason:      req.TriggerReason,
		TargetSolSessionID: req.TargetSolSessionID,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkHandoffToDTO(*handoff)
	projectLinkWrite(c, &view, nil)
}

// ---- Device 端 8 条路由 ----

func (h *AIProjectLinkHandler) Register(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 8192)
	defer cancel()
	var req dto.AIProjectLinkRegisterReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	link, err := h.app.RegisterLink(ctx, service.AIProjectLinkRegisterCommand{
		Token:            projectLinkDeviceToken(c),
		LinkID:           req.LinkID,
		ProjectID:        req.ProjectID,
		WorkspaceID:      req.WorkspaceID,
		WorkspaceLabel:   req.WorkspaceLabel,
		Engine:           req.Engine,
		NativeSessionID:  req.NativeSessionID,
		InstanceID:       req.InstanceID,
		AllowSolFallback: req.AllowSolFallback,
		Capabilities: do.ProjectLinkCapabilities{
			Protocol:               req.Capabilities.Protocol,
			SupportsResume:         req.Capabilities.SupportsResume,
			SupportsInterrupt:      req.Capabilities.SupportsInterrupt,
			SupportsAttachments:    req.Capabilities.SupportsAttachments,
			SupportsRemoteApproval: req.Capabilities.SupportsRemoteApproval,
		},
		HistoryAnchor: req.HistoryAnchor,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkToDTO(*link, time.Now())
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) DeviceDisable(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkDeviceDisableReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	link, err := h.app.DisableLinkByDevice(ctx, service.AIProjectLinkDeviceDisableCommand{
		Token:      projectLinkDeviceToken(c),
		LinkID:     req.LinkID,
		InstanceID: req.InstanceID,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkToDTO(*link, time.Now())
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) Heartbeat(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkHeartbeatReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	var caps *do.ProjectLinkCapabilities
	if req.Capabilities != nil {
		caps = &do.ProjectLinkCapabilities{
			Protocol:               req.Capabilities.Protocol,
			SupportsResume:         req.Capabilities.SupportsResume,
			SupportsInterrupt:      req.Capabilities.SupportsInterrupt,
			SupportsAttachments:    req.Capabilities.SupportsAttachments,
			SupportsRemoteApproval: req.Capabilities.SupportsRemoteApproval,
		}
	}
	link, err := h.app.Heartbeat(ctx, service.AIProjectLinkHeartbeatCommand{
		Token:        projectLinkDeviceToken(c),
		LinkID:       req.LinkID,
		InstanceID:   req.InstanceID,
		SwitchEpoch:  req.SwitchEpoch,
		WriterState:  req.WriterState,
		Capabilities: caps,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkToDTO(*link, time.Now())
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) MirrorInput(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 64<<10)
	defer cancel()
	var req dto.AIProjectLinkMirrorInputReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	input, err := h.app.MirrorTerminalInput(ctx, service.AIProjectLinkMirrorInputCommand{
		Token:       projectLinkDeviceToken(c),
		LinkID:      req.LinkID,
		RequestID:   req.RequestID,
		InstanceID:  req.InstanceID,
		SwitchEpoch: req.SwitchEpoch,
		Content:     req.Content,
		Status:      req.Status,
		TurnID:      req.TurnID,
		Answer:      req.Answer,
		Message:     req.Message,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkInputToDTO(*input)
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) Claim(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkClaimReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	input, err := h.app.ClaimInput(ctx, service.AIProjectLinkClaimCommand{
		Token:       projectLinkDeviceToken(c),
		LinkID:      req.LinkID,
		InstanceID:  req.InstanceID,
		SwitchEpoch: req.SwitchEpoch,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, convert.AIProjectLinkClaimToDTO(input), nil)
}

func (h *AIProjectLinkHandler) Report(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 64<<10)
	defer cancel()
	var req dto.AIProjectLinkReportReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	res, err := h.app.ReportInput(ctx, service.AIProjectLinkReportCommand{
		Token:       projectLinkDeviceToken(c),
		LinkID:      req.LinkID,
		RequestID:   req.RequestID,
		InstanceID:  req.InstanceID,
		SwitchEpoch: req.SwitchEpoch,
		Lease:       req.Lease,
		Phase:       req.Phase,
		TurnID:      req.TurnID,
		Answer:      req.Answer,
		Message:     req.Message,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, &dto.AIProjectLinkReportResp{
		Input:         convert.AIProjectLinkInputToDTO(res.Input),
		StaleArchived: res.StaleArchived,
	}, nil)
}

func (h *AIProjectLinkHandler) UploadLedger(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 64<<10)
	defer cancel()
	var req dto.AIProjectLinkLedgerReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	cmds := make([]do.LedgerCommandRecord, 0, len(req.VerifiedCommands))
	for _, cmd := range req.VerifiedCommands {
		cmds = append(cmds, do.LedgerCommandRecord{
			Command:    cmd.Command,
			ExitCode:   cmd.ExitCode,
			Summary:    cmd.Summary,
			ExecutedAt: cmd.ExecutedAt,
		})
	}
	ledger, err := h.app.UploadLedger(ctx, service.AIProjectLinkLedgerCommand{
		Token:      projectLinkDeviceToken(c),
		InstanceID: req.InstanceID,
		Ledger: do.SessionLedger{
			LedgerID:         req.LedgerID,
			LinkID:           req.LinkID,
			Engine:           req.Engine,
			NativeSessionID:  req.NativeSessionID,
			SwitchEpoch:      req.SwitchEpoch,
			LedgerSeq:        req.LedgerSeq,
			CapturedAt:       req.CapturedAt,
			GitHead:          req.GitHead,
			GitBranch:        req.GitBranch,
			GitStatusSummary: req.GitStatusSummary,
			GitDiffStat:      req.GitDiffStat,
			VerifiedCommands: cmds,
			UserDecisions:    req.UserDecisions,
			UnfinishedItems:  req.UnfinishedItems,
			UncertainItems:   req.UncertainItems,
			TranscriptAnchor: req.TranscriptAnchor,
			ContentSHA256:    req.ContentSHA256,
		},
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AISessionLedgerToDTO(*ledger)
	projectLinkWrite(c, &view, nil)
}

func (h *AIProjectLinkHandler) AckStopHandoff(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 8192)
	defer cancel()
	var req dto.AIProjectLinkAckStopReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	res, err := h.app.AckStopHandoff(ctx, service.AIProjectLinkAckStopCommand{
		Token:       projectLinkDeviceToken(c),
		HandoffID:   req.HandoffID,
		InstanceID:  req.InstanceID,
		LedgerID:    req.LedgerID,
		SolReady:    req.SolReady,
		ToSessionID: req.ToSessionID,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	projectLinkWrite(c, &dto.AIProjectLinkAckStopResp{
		Handoff: convert.AIProjectLinkHandoffToDTO(res.Handoff),
		Link:    convert.AIProjectLinkToDTO(res.Link, time.Now()),
	}, nil)
}
