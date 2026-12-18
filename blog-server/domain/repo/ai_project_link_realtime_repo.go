package repo

import "blog-server/domain/do"

// ProjectLinkRealtimeSession 用有界事件队列隔离每个连接；Close 必须幂等且不能阻塞发布者。
type ProjectLinkRealtimeSession interface {
	Events() <-chan do.ProjectLinkRealtimeEvent
	Done() <-chan struct{}
	Close()
}

// AIProjectLinkRealtimeHub 只维护内存实时连接和审批表，不执行网络 IO 或业务权限判断。
// Update 的回调返回错误时不提交；App 如需保留过期变更，须先捕获领域冲突并返回 nil，再在事务外报告冲突。
type AIProjectLinkRealtimeHub interface {
	ConnectDevice(do.ProjectLinkRealtimeBinding) (ProjectLinkRealtimeSession, error)
	Subscribe(adminID uint64, linkID string) (ProjectLinkRealtimeSession, error)
	Update(adminID uint64, linkID string, change func(*do.ProjectLinkRealtimeState) error) error
	PublishDevice(adminID uint64, event do.ProjectLinkRealtimeEvent)
	PublishSubscribers(adminID uint64, event do.ProjectLinkRealtimeEvent)
	// expectedEpoch 缺省时兼容原调用；传入时只撤销同一 epoch，迟到旧请求不能撤销新连接。
	DisconnectDevice(adminID uint64, linkID string, expectedEpoch ...uint64)
}
