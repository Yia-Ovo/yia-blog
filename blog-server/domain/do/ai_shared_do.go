package do

import "time"

// AISharedRecord 汇总资料所有者的面试消息；来源用于展示，不把历史变成新任务。
type AISharedRecord struct {
	AdminID     uint64
	Revision    uint64
	Context     string
	ContextHash string
	Messages    []AISharedMessage
}

// AISharedMessage 的 ID 在来源端产生后保持不变；同步只追加，不覆盖已保存消息。
type AISharedMessage struct {
	ID, Source, Role, Content string
	CreateAt                  time.Time
}

// AISharedView 是共享记录的分页结果，不依赖HTTP响应类型。
type AISharedView struct {
	Revision    uint64
	Context     string
	ContextHash string
	Messages    []AISharedMessage
	NextAfter   uint64
	NextBefore  uint64
	Total       int
}
