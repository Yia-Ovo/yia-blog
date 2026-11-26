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
}

type AIBridgeDevice struct {
	ID, Name, TokenHash string
	TokenVersion        uint64
	CreatedAt, LastSeen time.Time
}

// AIBridgeJob 固定一次请求的执行端；旧记录 Executor 为空时属于电脑。
// Answer 独立保存服务器完成的答复，不随 Codex 导入快照覆盖或作为新任务重放。
type AIBridgeJob struct {
	ID, ThreadID, Content, Status, Lease, TurnID, Message string
	Executor, Answer                                      string
	CreatedAt, UpdatedAt, LeaseUntil                      time.Time
}
