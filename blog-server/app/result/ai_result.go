// Package result contains application outcomes; HTTP contracts are mapped by API.
package result

import (
	"time"
)

type AIAttachment struct {
	Name      string
	MediaType string
	Data      string
}

type AIConversation struct {
	StudyID             string
	OriginLinkProjectID string
	OriginLinkID        string
	OriginLinkUpdatedAt *time.Time
	ForkSnapshotID      string
	ForkNotes           string
	SharedRecordID      string
	ModelKey            string
	OriginImportID      string
	ContextMode         string
	ID                  string
	Title               string
	UpdateAt            time.Time
	Messages            []AIMessage
}

type AIImportedThread struct {
	ID               string
	Title            string
	UpdatedAt        time.Time
	Archived         *bool
	CatalogUpdatedAt time.Time
	Messages         []AIMessage
	TotalMessages    int
	NextBefore       int
}

type AIMessage struct {
	ID          string
	ModelKey    string
	Role        string
	Content     string
	Status      string
	CreateAt    time.Time
	Sources     []AISource
	Attachments []AIAttachment
	// ClientRequestID 和 BridgeAttachments 由原会话与私人附件任务核对后返回，不包含图片字节或文件路径。
	ClientRequestID   string
	BridgeAttachments []AIBridgeAttachment
}

type AIModelOption struct {
	ID    string
	Name  string
	Model string
}

type AIOverview struct {
	ForkSnapshots           bool
	Models                  []AIModelOption
	Model                   string
	Memory                  string
	ProjectMemory           string
	DailyLimit              int
	Used                    int
	KnowledgeDocuments      int
	PrivateKnowledgeEnabled bool // 服务端能力结果，仅用于界面说明。
	WebSearchEnabled        bool
	Conversations           []AIConversation
}

type AISource struct {
	Excerpt   string
	Path      string
	Line      int
	UpdatedAt time.Time
}
