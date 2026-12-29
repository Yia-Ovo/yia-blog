package do

// AIBridgeCancelResult 保留指定会话的原记录，并逐条确认是否已退出排队。
type AIBridgeCancelResult struct {
	Jobs         []AIBridgeJob
	CancelledIDs []string
	NotCancelled []AIBridgeCancelFailure
}

// AIBridgeCancelFailure 的原因是稳定状态键，不把已领取任务报作取消成功。
type AIBridgeCancelFailure struct{ ID, Status, Reason string }
