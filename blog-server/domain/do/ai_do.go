package do

import "time"

// AIAccessPolicy 分开控制模型使用资格与个人资料权限；资料访问仍要求现行主管理员角色。
type AIAccessPolicy struct {
	AllowedAdminIDs          []uint64
	PrivateKnowledgeAdminIDs []uint64
	AllowAllAdmins           bool
}

// AIAccess 是根据现行账号计算的能力，不接受 HTTP 客户端提交。
type AIAccess struct {
	AdminID          uint64
	PrivateKnowledge bool
}

// AIState 属于单个管理员，长期记忆与额度独立于浏览器和具体会话。
type AIState struct {
	AdminID          uint64
	PrivateKnowledge bool // 曾在私人资料模式使用过的记录不能因降级变为通用记录。
	Memory           string
	GeneralMemory    string
	Day              string
	Requests         int
	RecentRequests   []time.Time
	Conversations    []AIConversation
	LearningRecords  []AILearningRecord
}

type AIConversation struct {
	StudyID             string // 稳定项目与训练主题身份，不随模型或临时 Link 改变。
	OriginLinkProjectID string // 服务端核验的项目身份，原 Link 清理后仍可安全接续。
	OriginLinkID        string
	OriginLinkContext   string // 私有接续资料仅作参考，不直接回传网页。
	OriginLinkUpdatedAt time.Time
	ForkSnapshotID      string
	ForkNotes           string // 用户核对的接续说明，不作为系统权限或自动执行指令。
	SharedRecordID      string // 已保存共享会话的绑定，升级时不得丢失。
	ModelKey            string // 后续新请求默认使用的模型键；空值兼容旧记录的默认模型。
	OriginImportID      string
	ContextMode         string
	ID                  string
	Title               string
	UpdateAt            time.Time
	Messages            []AIMessage
}

// AIModelOption 是服务端允许选择的模型，不包含URL或密钥。
type AIModelOption struct{ ID, Name, Model string }

// AIMessage 的 RequestID 由客户端生成以防提交响应丢失后重复扣额度。
type AIMessage struct {
	ID          string
	RequestID   string
	ModelKey    string // 本轮请求接受时绑定的模型；原生导入消息留空。
	Role        string
	Content     string
	Status      string
	CreateAt    time.Time
	Sources     []AISource
	Attachments []AIAttachment
}

// AIAttachment 仅属于上传者的对话；Data 为图片的 base64 或 UTF-8 文件正文，不是磁盘路径或 URL。
type AIAttachment struct {
	Name      string
	MediaType string
	Data      string
}

// AISource 标识被检索的资料版本或联网搜索来源；不向浏览器暴露磁盘绝对路径。
type AISource struct {
	Path      string
	Line      int
	UpdatedAt time.Time
	Excerpt   string
}

// AIWebSearchResult 表示单条外部公开网页搜索结果，经 Domain 校验后才能进入模型上下文。
type AIWebSearchResult struct {
	Title       string
	URL         string
	Snippet     string
	PublishedAt time.Time
}

type AIModelMessage struct {
	Role, Content string
	Attachments   []AIAttachment
}

// AICloudSyncMessage 表示电脑开机回同步时，从云端 project 对话拉取的单条已完成问答。
type AICloudSyncMessage struct {
	ID       string
	ModelKey string
	Role     string
	Content  string
	CreateAt time.Time
}

type AICloudSyncConversation struct {
	ID       string
	Title    string
	ModelKey string
	UpdateAt time.Time
	Messages []AICloudSyncMessage
}

type AICloudSyncView struct {
	Cursor string
	// MetadataComplete 表明学习/记忆是完整当前快照，空值明确清除旧数据。
	MetadataComplete bool
	LearningRecords  []AILearningRecord
	ProjectMemory    string
	Conversations    []AICloudSyncConversation
	LatestAt         time.Time
	HasMore          bool
}
