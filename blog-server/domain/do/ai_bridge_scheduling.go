package do

// AIBridgeHeldJob 是电脑当前观察任务的租约证明，不含提示词或文件。
type AIBridgeHeldJob struct{ ID, Lease string }
