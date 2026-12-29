package consts

import "time"

const (
	AIBridgePairDuration                = 10 * time.Minute
	AIBridgeOnlineDuration              = 45 * time.Second
	AIBridgeClaimDuration               = 2 * time.Minute
	AIBridgeRunDuration                 = 20 * time.Minute
	AIBridgeQueueDuration               = 24 * time.Hour
	AIBridgeQueued                      = "queued"
	AIBridgeCancelled                   = "cancelled"
	AIBridgeClaimed                     = "claimed"
	AIBridgeRunning                     = "running"
	AIBridgeCompleted                   = "completed"
	AIBridgeFailed                      = "failed"
	AIBridgeUncertain                   = "uncertain"
	AIBridgeMaxJobs                     = 200
	AIBridgeMaxPending                  = 20
	AIBridgeDailyLimit                  = 50
	AIBridgeStateVersion                = 3
	AIBridgeExecutorDesktop             = "desktop"
	AIBridgeExecutorAPI                 = "api"
	AIBridgeAttachmentMaxBytes          = 5 << 20
	AIBridgeAttachmentBodyMaxBytes      = 6 << 20
	AIBridgeAttachmentMaxCount          = 3
	AIBridgeAttachmentMaxRecords        = 128
	AIBridgeAttachmentCleanupMaxRecords = 16
	AIBridgeAttachmentQuotaBytes        = 64 << 20
	AIBridgeAttachmentNameMaxRunes      = 120
	AIBridgeAttachmentNameMaxBytes      = 240
	AIBridgeAttachmentUploadDuration    = time.Hour
	AIBridgeAttachmentRetention         = 7 * 24 * time.Hour
	AIBridgeAttachmentRequestTimeout    = 30 * time.Second
)
