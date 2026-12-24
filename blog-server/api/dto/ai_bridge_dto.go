package dto

import "time"

// AIBridgeView 不包含配对码、设备令牌摘要或执行租约。
type AIBridgeView struct {
	DeviceID     string        `json:"device_id"`
	DeviceName   string        `json:"device_name"`
	Online       bool          `json:"online"`
	LastSeen     time.Time     `json:"last_seen"`
	ThreadIDs    []string      `json:"thread_ids"`
	Jobs         []AIBridgeJob `json:"jobs"`
	FilesEnabled bool          `json:"files_enabled"`
}

type AIBridgeJob struct {
	ID          string               `json:"id"`
	ThreadID    string               `json:"thread_id"`
	Content     string               `json:"content"`
	Status      string               `json:"status"`
	TurnID      string               `json:"turn_id,omitempty"`
	Message     string               `json:"message"`
	Executor    string               `json:"executor"`
	Answer      string               `json:"answer,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	ReviewedAt  *time.Time           `json:"reviewed_at,omitempty"` // nil 表示尚未确认，不改变任务状态。
	Attachments []AIBridgeAttachment `json:"attachments,omitempty"`
}

// AIBridgeAttachment 只返回已保存原文件的元数据，不暴露文件正文、服务器路径或账号归属字段。
type AIBridgeAttachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

type AIBridgePair struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type AIBridgeRegistration struct {
	DeviceID string `json:"device_id"`
	Token    string `json:"token"` // 仅在配对成功时返回一次，浏览器不会得到设备令牌。
}

type AIBridgeRegisterReq struct {
	Code string `json:"code" binding:"required,max=100"`
	Name string `json:"name" binding:"required,max=80"`
}

type AIBridgeSendReq struct {
	ID            string   `json:"id" binding:"required,max=64"`
	ThreadID      string   `json:"thread_id" binding:"required,max=64"`
	Content       string   `json:"content" binding:"max=4000"`
	AttachmentIDs []string `json:"attachment_ids" binding:"max=3,dive,required,min=16,max=64"`
	WebSearch     *bool    `json:"web_search"` // nil 表示离线云端回复按领域规则默认智能联网，显式 true/false 可覆盖。
}

// AIBridgeReviewReq 只接收记录编号，身份和确认时间均由服务器确定。
type AIBridgeReviewReq struct {
	ID string `json:"id" binding:"required,min=16,max=64"`
}

// AIBridgeClientReq 的缺失字段兼容旧设备；只有本次请求明确支持时才可领取附件任务。
type AIBridgeClientReq struct {
	SupportsAttachments bool              `json:"supports_attachments"`
	ConcurrentJobs      bool              `json:"concurrent_jobs"`
	ActiveJobs          []AIBridgeHeldJob `json:"active_jobs" binding:"max=2,dive"`
	SkipThreadIDs       []string          `json:"skip_thread_ids" binding:"max=20,dive,min=16,max=64"`
}

// AIBridgeHeldJob 只能跳过当前设备已持有且租约仍有效的任务。
type AIBridgeHeldJob struct {
	ID    string `json:"id" binding:"required,min=16,max=64"`
	Lease string `json:"lease" binding:"required,max=64"`
}

// AIBridgeAttachmentReq 必须使用当前设备令牌及任务租约，文件不能通过公开 URL 读取。
// Offset 和 Limit 同时省略时返回整文件（兼容旧设备），同时传入时返回对应分片字节。
type AIBridgeAttachmentReq struct {
	JobID        string `json:"job_id" binding:"required,min=16,max=64"`
	AttachmentID string `json:"attachment_id" binding:"required,min=16,max=64"`
	Lease        string `json:"lease" binding:"required,max=64"`
	Offset       *int64 `json:"offset,omitempty"`
	Limit        *int64 `json:"limit,omitempty"`
}

// AIBridgeAttachmentDownloadReq 供现行超管在网页端下载原文件，支持可选分片续传。
type AIBridgeAttachmentDownloadReq struct {
	ThreadID     string `json:"thread_id" binding:"required,min=16,max=64"`
	AttachmentID string `json:"attachment_id" binding:"required,min=16,max=64"`
	Offset       *int64 `json:"offset,omitempty"`
	Limit        *int64 `json:"limit,omitempty"`
}

// AIBridgeAttachmentPreviewReq 只指定原会话和附件标识；身份来自管理员鉴权。
// Variant 可选 thumb / display / original；省略时沿用 Original（false=thumb，true=original）。
type AIBridgeAttachmentPreviewReq struct {
	ThreadID     string `json:"thread_id" binding:"required,min=16,max=64"`
	AttachmentID string `json:"attachment_id" binding:"required,min=16,max=64"`
	Original     bool   `json:"original"`
	Variant      string `json:"variant,omitempty"`
}

type AIBridgeReportReq struct {
	ID      string `json:"id" binding:"required,max=64"`
	Lease   string `json:"lease" binding:"required,max=64"`
	Phase   string `json:"phase" binding:"required,oneof=queued running completed failed uncertain"`
	TurnID  string `json:"turn_id" binding:"max=128"`
	Message string `json:"message" binding:"max=1000"`
}

type AIBridgeClaim struct {
	Job   AIBridgeJob `json:"job"`
	Lease string      `json:"lease"`
}

// AIBridgeCapabilities 让旧电脑端忽略可选能力，新客户端按能力读取离线答复与分片附件。
type AIBridgeCapabilities struct {
	ArchiveCatalog     bool `json:"archive_catalog"`
	OfflineHistory     bool `json:"offline_history"`
	ConcurrentJobs     bool `json:"concurrent_jobs"`
	ChunkedAttachments bool `json:"chunked_attachments"`
}

type AIBridgeCatalogReq struct {
	ObservedAt time.Time              `json:"observed_at" binding:"required"`
	Entries    []AIBridgeCatalogEntry `json:"entries" binding:"required,min=1,max=100,dive"`
}

type AIBridgeCatalogEntry struct {
	ID       string `json:"id" binding:"required,min=16,max=64"`
	Archived *bool  `json:"archived" binding:"required"`
}

type AIBridgeOfflineHistoryReq struct {
	ThreadID string `json:"thread_id" binding:"max=64"`
}

// AIBridgeOfflineHistory 只包含已完成的 API 答复；没有设备密钥或执行租约。
type AIBridgeOfflineHistory struct {
	Jobs []AIBridgeJob `json:"jobs"`
}
