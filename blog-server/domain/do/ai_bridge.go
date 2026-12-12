package do

import "time"

// AIBridgeState 只属于资料所有者；设备凭据只保存摘要，队列与网页模型聊天分开。
type AIBridgeState struct {
	AdminID     uint64
	PairHash    string
	PairVersion uint64
	PairUntil   time.Time
	Device      AIBridgeDevice
	Threads     map[string]string // Codex ID -> 已由本机验证的项目名，不接受网页指定本机路径。
	Day         string
	Requests    int
	Jobs        []AIBridgeJob
	Attachments []AIBridgeAttachment // 文件正文独立存储；这里只保留本账号的上传记录与绑定关系。
}

type AIBridgeDevice struct {
	ID, Name, TokenHash string
	TokenVersion        uint64
	CreatedAt, LastSeen time.Time
	SupportsAttachments bool // 最近一次设备请求声明的接收能力，离线时保留。
}

// AIBridgeJob 固定一次请求的执行端；旧记录 Executor 为空时属于电脑。
// Answer 独立保存服务器完成的答复，不随 Codex 导入快照覆盖或作为新任务重放。
type AIBridgeJob struct {
	ID, ThreadID, Content, Status, Lease, TurnID, Message string
	Executor, Answer                                      string
	CreatedAt, UpdatedAt, LeaseUntil                      time.Time
	ReviewedAt                                            *time.Time // 仅记录所有者已查看，nil 兼容旧记录；不改变执行状态。
	Attachments                                           []AIBridgeAttachment
}

// AIBridgeAttachment 的 AdminID/ThreadID/JobID 由领域规则绑定，不接受客户端提交。
// SHA256 与 Size 对应原始字节；文件名只用于展示和电脑受控目录内保存，不是服务器路径。
type AIBridgeAttachment struct {
	ID, Name, MediaType, SHA256 string
	AdminID                     uint64
	ThreadID, JobID             string
	Size                        int64
	CreatedAt, ExpiresAt        time.Time
}

// AIBridgeAttachmentCleanup 由领域规则计算保留清单、过期宽限和剩余删除预算。
type AIBridgeAttachmentCleanup struct {
	RetainedIDs []string
	Before      time.Time
	MaxDeletes  int
}
