package router

import (
	"blog-server/api/handler"
	"blog-server/middleware"
	"github.com/gin-gonic/gin"
)

func (r *Router) aiRouter(v1 *gin.RouterGroup) {
	// 测试容器和禁用 AI 的旧部署仍可注册其他业务路由。
	if r.c.AIApp != nil {
		g := v1.Group("/admin/ai", middleware.DefaultAdminAuth())
		h := handler.NewAIHandler(r.c.AIApp)
		h.ConfigureStreamAdminAuth(middleware.CheckAIAdminStream)
		g.GET("/overview", h.Overview)
		g.GET("/conversation", h.Conversation)
		g.GET("/events", h.StreamEvents)
		// HTTP 入口先检查超管，Domain 仍重新核验现行账号和资料归属。
		private := g.Group("", middleware.AdminSuperAuth())
		private.GET("/shared", h.Shared)
		private.GET("/imports", h.ImportedThreads)
		private.GET("/import", h.ImportedThread)
		private.POST("/fork", h.PrepareFork)
		private.GET("/fork/source", h.ForkSource)
		private.POST("/import", h.SyncImportedThread)
		private.GET("/workspace", h.Workspace)
		private.POST("/job", h.CreateCodeJob)
		private.POST("/job/publish", h.PublishCodeJob)
		private.GET("/bridge", h.Bridge)
		private.POST("/bridge/pair", h.PairBridge)
		private.POST("/bridge/revoke", h.RevokeBridge)
		private.POST("/bridge/review", h.ReviewBridge)
		private.POST("/bridge/cancel", h.CancelBridge)
		private.POST("/bridge/send", h.SendBridge)
		private.POST("/bridge/attachment", h.UploadBridgeAttachment)
		private.POST("/bridge/attachment/preview", h.PreviewBridgeAttachment)
		private.POST("/bridge/attachment/download", h.DownloadAdminBridgeAttachment)
		private.GET("/learning", h.ListLearning)
		private.POST("/learning", h.SaveLearning)
		private.POST("/learning/delete", h.DeleteLearning)
		g.POST("/message/action", h.MessageAction)
		g.POST("/send", h.Send)
		g.POST("/memory", h.SetMemory)
		g.POST("/delete", h.DeleteConversation)
		g.POST("/chat/model", h.SelectCloudChatModel)
		private.POST("/chat/open", h.OpenCloudChat)
		worker := v1.Group("/internal/ai")
		worker.POST("/claim", h.ClaimCodeJob)
		worker.POST("/report", h.ReportCodeJob)
		// 电脑主动联网，使用一次性配对码换取独立设备凭据；每个调用仍核对当前所有者。
		bridge := v1.Group("/device/ai")
		bridge.POST("/shared", h.SyncShared)
		bridge.POST("/cloud-sync", h.CloudSync)
		bridge.POST("/register", h.RegisterBridge)
		bridge.POST("/heartbeat", h.BridgeHeartbeat)
		bridge.POST("/offline-history", h.BridgeOfflineHistory)
		bridge.POST("/sync", h.SyncBridgeThread)
		bridge.POST("/catalog", h.SyncBridgeCatalog)
		bridge.POST("/claim", h.ClaimBridge)
		bridge.POST("/report", h.ReportBridge)
		bridge.POST("/attachment", h.DownloadBridgeAttachment)
		bridge.POST("/chat/open", h.DeviceOpenCloudChat)
		bridge.POST("/chat/model", h.DeviceSelectCloudChatModel)
		bridge.POST("/chat/send", h.DeviceSendCloudChat)
		bridge.GET("/chat/conversation", h.DeviceCloudChatConversation)
		bridge.GET("/chat/events", h.DeviceCloudChatEvents)
	}
	r.aiProjectLinkRouter(v1)
	r.aiProjectLinkRecoveryRouter(v1)
	r.aiStudyRouter(v1)
}

func (r *Router) aiProjectLinkRouter(v1 *gin.RouterGroup) {
	if r.c.AIProjectLinkApp == nil {
		return
	}
	h := handler.NewAIProjectLinkHandler(r.c.AIProjectLinkApp)
	h.ConfigureRealtimeAdminAuth(middleware.CheckAIProjectLinkAdminStream)
	adminLink := v1.Group("/admin/ai/link", middleware.DefaultAdminAuth(), middleware.AdminSuperAuth())
	adminLink.GET("/list", h.List)
	adminLink.GET("/detail", h.Detail)
	adminLink.POST("/disable", h.AdminDisable)
	adminLink.POST("/delete", h.AdminDelete)
	adminLink.POST("/send", h.Send)
	adminLink.POST("/review", h.Review)
	adminLink.POST("/handoff/sol", h.HandoffSol)
	adminLink.GET("/events", h.Events)
	adminLink.POST("/approval", h.DecideApproval)

	deviceLink := v1.Group("/device/ai/link")
	deviceLink.POST("/register", h.Register)
	deviceLink.POST("/disable", h.DeviceDisable)
	deviceLink.POST("/heartbeat", h.Heartbeat)
	deviceLink.POST("/input/mirror", h.MirrorInput)
	deviceLink.POST("/claim", h.Claim)
	deviceLink.POST("/report", h.Report)
	deviceLink.POST("/ledger", h.UploadLedger)
	deviceLink.POST("/handoff/ack-stop", h.AckStopHandoff)
	deviceLink.GET("/ws", h.DeviceWebSocket)
}
