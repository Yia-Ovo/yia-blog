package dto

import "time"

// AIBridgeView 不包含配对码、设备令牌摘要或执行租约。
type AIBridgeView struct {
	DeviceID   string        `json:"device_id"`
	DeviceName string        `json:"device_name"`
	Online     bool          `json:"online"`
	LastSeen   time.Time     `json:"last_seen"`
	ThreadIDs  []string      `json:"thread_ids"`
	Jobs       []AIBridgeJob `json:"jobs"`
}

type AIBridgeJob struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	Content   string    `json:"content"`
	Status    string    `json:"status"`
	TurnID    string    `json:"turn_id,omitempty"`
	Message   string    `json:"message"`
	Executor  string    `json:"executor"`
	Answer    string    `json:"answer,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AIBridgePair struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type AIBridgeRegistration struct {
	DeviceID string `json:"device_id"`
	Token    string `json:"token"` // 仅在配对成功时返回一次，浏览器不会得到设备令牌。
}

type AIBridgeRegisterReq struct {
	Code string `json:"code" binding:"required,max=100"`
	Name string `json:"name" binding:"required,max=80"`
}

type AIBridgeSendReq struct {
	ID       string `json:"id" binding:"required,max=64"`
	ThreadID string `json:"thread_id" binding:"required,max=64"`
	Content  string `json:"content" binding:"required,max=4000"`
}

type AIBridgeReportReq struct {
	ID      string `json:"id" binding:"required,max=64"`
	Lease   string `json:"lease" binding:"required,max=64"`
	Phase   string `json:"phase" binding:"required,oneof=queued running completed failed uncertain"`
	TurnID  string `json:"turn_id" binding:"max=128"`
	Message string `json:"message" binding:"max=1000"`
}

type AIBridgeClaim struct {
	Job   AIBridgeJob `json:"job"`
	Lease string      `json:"lease"`
}

// AIBridgeCapabilities 让旧电脑端忽略可选能力，新客户端按能力读取离线答复。
type AIBridgeCapabilities struct {
	OfflineHistory bool `json:"offline_history"`
}

type AIBridgeOfflineHistoryReq struct {
	ThreadID string `json:"thread_id" binding:"max=64"`
}

// AIBridgeOfflineHistory 只包含已完成的 API 答复；没有设备密钥或执行租约。
type AIBridgeOfflineHistory struct {
	Jobs []AIBridgeJob `json:"jobs"`
}
