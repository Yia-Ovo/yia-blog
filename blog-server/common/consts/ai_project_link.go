package consts

import "time"

const (
	// AIProjectLinkStateVersion 独立项目双端互通状态文件版本，不与旧 AIBridgeState 混用。
	AIProjectLinkStateVersion = 1

	AIProjectLinkStateMaxBytes     = 8 << 20
	AIProjectLinkMaxLinks          = 64
	AIProjectLinkMaxInputs         = 300
	AIProjectLinkMaxPendingPerLink = 20
	AIProjectLinkMaxHandoffs       = 64
	AIProjectLinkMaxLedgers        = 64
	AIProjectLinkLedgerMaxBytes    = 32 << 10
	AIProjectLinkLedgerMaxCommands = 32
	AIProjectLinkLedgerMaxItems    = 32

	AIProjectLinkContentMaxRunes    = 4000
	AIProjectLinkAnswerMaxRunes     = 12000
	AIProjectLinkMessageMaxRunes    = 1000
	AIProjectLinkAttachmentMaxCount = 3

	AIProjectLinkRequestTimeout = 3 * time.Second
	AIProjectLinkOnlineDuration = 45 * time.Second
	AIProjectLinkClaimDuration  = 2 * time.Minute
	AIProjectLinkRunDuration    = 20 * time.Minute

	// 执行器标识
	AIProjectLinkEngineSol  = "sol"
	AIProjectLinkEngineCC   = "cc"
	AIProjectLinkEngineNeon = "neon"

	// 协议能力标识
	AIProjectLinkProtocolAppServer  = "app_server"
	AIProjectLinkProtocolStreamJSON = "stream_json"
	AIProjectLinkProtocolACP        = "acp"

	// 单写者状态
	AIProjectLinkWriterIdle      = "idle"
	AIProjectLinkWriterRunning   = "running"
	AIProjectLinkWriterStopping  = "stopping"
	AIProjectLinkWriterHandedOff = "handed_off"
	AIProjectLinkWriterUncertain = "uncertain"
	AIProjectLinkWriterOffline   = "offline"

	// 输入来源
	AIProjectLinkSourceMobile   = "mobile"
	AIProjectLinkSourceTerminal = "terminal"

	// 输入状态
	AIProjectLinkInputQueued        = "queued"
	AIProjectLinkInputClaimed       = "claimed"
	AIProjectLinkInputRunning       = "running"
	AIProjectLinkInputCompleted     = "completed"
	AIProjectLinkInputFailed        = "failed"
	AIProjectLinkInputUncertain     = "uncertain"
	AIProjectLinkInputCancelled     = "cancelled"
	AIProjectLinkInputStaleArchived = "stale_archived"

	// Sol 接力触发原因
	AIProjectLinkTriggerEngineUnavailable = "engine_unavailable"
	AIProjectLinkTriggerExplicitFailure   = "explicit_failure"
	AIProjectLinkTriggerUserManual        = "user_manual"
	AIProjectLinkTriggerUncertainResolved = "uncertain_resolved"

	// Sol 接力阶段
	AIProjectLinkHandoffRequested       = "requested"
	AIProjectLinkHandoffAwaitingStopAck = "awaiting_stop_ack"
	AIProjectLinkHandoffStopConfirmed   = "stop_confirmed"
	AIProjectLinkHandoffActivated       = "activated"
	AIProjectLinkHandoffWaitingSol      = "waiting_sol"
	AIProjectLinkHandoffAborted         = "aborted"
)
