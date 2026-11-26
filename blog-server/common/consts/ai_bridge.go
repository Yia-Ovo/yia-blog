package consts

import "time"

const (
	AIBridgePairDuration    = 10 * time.Minute
	AIBridgeOnlineDuration  = 45 * time.Second
	AIBridgeClaimDuration   = 2 * time.Minute
	AIBridgeRunDuration     = 20 * time.Minute
	AIBridgeQueueDuration   = 24 * time.Hour
	AIBridgeQueued          = "queued"
	AIBridgeClaimed         = "claimed"
	AIBridgeRunning         = "running"
	AIBridgeCompleted       = "completed"
	AIBridgeFailed          = "failed"
	AIBridgeUncertain       = "uncertain"
	AIBridgeMaxJobs         = 200
	AIBridgeMaxPending      = 20
	AIBridgeDailyLimit      = 50
	AIBridgeStateVersion    = 2
	AIBridgeExecutorDesktop = "desktop"
	AIBridgeExecutorAPI     = "api"
)
