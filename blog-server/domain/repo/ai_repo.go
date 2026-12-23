package repo

import (
	"blog-server/domain/do"
	"context"
)

// AIStateRepo 在锁内读、修改并原子保存管理员资料，回调失败时不提交。
type AIStateRepo interface {
	Update(context.Context, uint64, func(*do.AIState) error) error
}

type AIKnowledgeRepo interface {
	Search(context.Context, string) ([]do.AISource, error)
	Info(context.Context) (int, error)
}

type AIModelRepo interface {
	Reply(context.Context, string, []do.AIModelMessage) (string, error)
}

// AIStreamingModelRepo 为支持实时增量回调的模型通道扩展接口；不破坏既有单测桩实现的 AIModelRepo。
type AIStreamingModelRepo interface {
	AIModelRepo
	ReplyStream(ctx context.Context, instructions string, messages []do.AIModelMessage, onDelta func(string)) (string, error)
}

// AIStreamSubscription 表示单条有界内存 SSE 订阅句柄。
type AIStreamSubscription interface {
	Events() <-chan do.AIStreamEvent
	Done() <-chan struct{}
	Close()
}

// AIStreamHub 管理进程内有界的网页 AI 实时流式推送，不触碰磁盘或网络。
type AIStreamHub interface {
	Subscribe(adminID uint64, conversationID string) (AIStreamSubscription, do.AIStreamSnapshot, error)
	Start(adminID uint64, conversationID, requestID, modelKey string)
	PublishDelta(adminID uint64, conversationID, requestID, modelKey, delta string)
	PublishStatus(adminID uint64, conversationID, requestID, modelKey, message string)
	Finish(adminID uint64, conversationID, requestID, modelKey string, failed bool, message string)
}

// AIWebSearchRepo 执行受控公开网页搜索；不得向其传递私有记忆、历史消息或附件。
type AIWebSearchRepo interface {
	Search(context.Context, string, int) ([]do.AIWebSearchResult, error)
}
