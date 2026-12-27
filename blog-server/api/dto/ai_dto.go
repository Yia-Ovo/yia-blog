package dto

import "time"

// AISendReq 仅接受服务端公布的模型键，不接受任意型号、URL、密钥、账号或磁盘路径。
type AISendReq struct {
	StudyID        string         `json:"study_id" binding:"omitempty,max=96"`
	OriginLinkID   string         `json:"origin_link_id" binding:"omitempty,min=16,max=64"`
	ForkSnapshotID string         `json:"fork_snapshot_id" binding:"omitempty,min=16,max=64"`
	ForkNotes      string         `json:"fork_notes" binding:"max=2000"`
	SharedRecordID string         `json:"shared_record_id" binding:"omitempty,max=64"`
	ModelKey       string         `json:"model_key" binding:"omitempty,max=64"`
	ConversationID string         `json:"conversation_id" binding:"required,max=64"`
	RequestID      string         `json:"request_id" binding:"required,max=64"`
	Content        string         `json:"content" binding:"max=4000"`
	Attachments    []AIAttachment `json:"attachments" binding:"max=3,dive"`
	ContextMode    string         `json:"context_mode" binding:"omitempty,oneof=general project"`
	ImportID       string         `json:"import_id" binding:"omitempty,max=64"`
	WebSearch      *bool          `json:"web_search"` // nil 表示按服务端领域规则默认智能联网，显式 true/false 可覆盖。
}

// AIAttachment 不接受服务器路径、外部 URL 或账号；格式和内容由 Domain 验证。
type AIAttachment struct {
	Name      string `json:"name" binding:"required,max=120"`
	MediaType string `json:"media_type" binding:"required,oneof=image/jpeg image/png text/plain"`
	Data      string `json:"data" binding:"required"`
}

type AIConversationReq struct {
	ID string `json:"id" form:"id" binding:"required,max=64"`
}
type AIMemoryReq struct {
	Memory      string `json:"memory" binding:"max=4000"`
	ContextMode string `json:"context_mode" binding:"omitempty,oneof=general project"`
}
type AISource struct {
	Excerpt   string    `json:"excerpt"`
	Path      string    `json:"path"`
	Line      int       `json:"line"`
	UpdatedAt time.Time `json:"updated_at"`
}
type AIMessage struct {
	ID          string         `json:"id"`
	ModelKey    string         `json:"model_key,omitempty"`
	Role        string         `json:"role"`
	Content     string         `json:"content"`
	Status      string         `json:"status"`
	CreateAt    time.Time      `json:"create_at"`
	Sources     []AISource     `json:"sources"`
	Attachments []AIAttachment `json:"attachments,omitempty"`
	// ClientRequestID 和 BridgeAttachments 由原会话与私人附件任务核对后返回，不包含图片字节或文件路径。
	ClientRequestID   string               `json:"client_request_id,omitempty"`
	BridgeAttachments []AIBridgeAttachment `json:"bridge_attachments,omitempty"`
}
type AIConversation struct {
	StudyID             string      `json:"study_id,omitempty"`
	OriginLinkProjectID string      `json:"origin_link_project_id,omitempty"`
	OriginLinkID        string      `json:"origin_link_id,omitempty"`
	OriginLinkUpdatedAt *time.Time  `json:"origin_link_updated_at,omitempty"`
	ForkSnapshotID      string      `json:"fork_snapshot_id,omitempty"`
	ForkNotes           string      `json:"fork_notes,omitempty"`
	SharedRecordID      string      `json:"shared_record_id,omitempty"`
	ModelKey            string      `json:"model_key,omitempty"`
	OriginImportID      string      `json:"origin_import_id,omitempty"`
	ContextMode         string      `json:"context_mode"`
	ID                  string      `json:"id"`
	Title               string      `json:"title"`
	UpdateAt            time.Time   `json:"update_at"`
	Messages            []AIMessage `json:"messages,omitempty"`
}

type AIImportReq struct {
	ID     string `form:"id" binding:"required,max=64"`
	Before int    `form:"before" binding:"min=0"`
}

type AIImportedThread struct {
	ID               string      `json:"id"`
	Title            string      `json:"title"`
	UpdatedAt        time.Time   `json:"updated_at"`
	Archived         *bool       `json:"archived,omitempty"`
	CatalogUpdatedAt time.Time   `json:"catalog_updated_at,omitempty"`
	Messages         []AIMessage `json:"messages,omitempty"`
	TotalMessages    int         `json:"total_messages"`
	NextBefore       int         `json:"next_before"`
}

// AISyncImportReq 仅接受项目标识和用户/助手文字，不接受账号、工具输出、角色或磁盘目录。
type AISyncImportReq struct {
	ID               string                `json:"id" binding:"required,max=64"`
	Title            string                `json:"title" binding:"required,max=200"`
	Workspace        string                `json:"workspace" binding:"required,oneof=yia-blog yia-project"`
	UpdatedAt        time.Time             `json:"updated_at" binding:"required"`
	Archived         *bool                 `json:"archived"`
	CatalogUpdatedAt time.Time             `json:"catalog_updated_at"`
	Messages         []AISyncImportMessage `json:"messages" binding:"required,min=1,max=20000,dive"`
}

type AISyncImportMessage struct {
	ID       string    `json:"id" binding:"required,max=128"`
	Role     string    `json:"role" binding:"required,oneof=user assistant"`
	Content  string    `json:"content" binding:"required,max=100000"`
	CreateAt time.Time `json:"create_at"`
	// ClientRequestID 是 Codex 用户消息保留的客户端请求标识；旧同步器可省略。
	ClientRequestID string `json:"client_request_id" binding:"omitempty,min=16,max=64"`
}
type AIOverview struct {
	ForkSnapshots           bool             `json:"fork_snapshots"`
	Models                  []AIModelOption  `json:"models"`
	Model                   string           `json:"model"`
	Memory                  string           `json:"memory"`
	ProjectMemory           string           `json:"project_memory,omitempty"`
	DailyLimit              int              `json:"daily_limit"`
	Used                    int              `json:"used"`
	KnowledgeDocuments      int              `json:"knowledge_documents"`
	PrivateKnowledgeEnabled bool             `json:"private_knowledge_enabled"` // 服务端能力结果，仅用于界面说明。
	WebSearchEnabled        bool             `json:"web_search_enabled"`
	Conversations           []AIConversation `json:"conversations"`
}

type AIModelOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}
