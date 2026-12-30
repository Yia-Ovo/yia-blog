// Package result contains application outcomes; HTTP contracts are mapped by API.
package result

import (
	"time"
)

type AIBridgeAttachment struct {
	ID        string
	Name      string
	MediaType string
	Size      int64
	SHA256    string
}

type AIBridgeClaim struct {
	Job   AIBridgeJob
	Lease string
}

type AIBridgeJob struct {
	ID          string
	ThreadID    string
	Content     string
	Status      string
	TurnID      string
	Message     string
	Executor    string
	Answer      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ReviewedAt  *time.Time // nil 表示尚未确认，不改变任务状态。
	Attachments []AIBridgeAttachment
}

type AIBridgeOfflineHistory struct {
	Jobs []AIBridgeJob
}

type AIBridgePair struct {
	Code      string
	ExpiresAt time.Time
}

type AIBridgeRegistration struct {
	DeviceID string
	Token    string // 仅在配对成功时返回一次，浏览器不会得到设备令牌。
}

type AIBridgeView struct {
	DeviceID     string
	DeviceName   string
	Online       bool
	LastSeen     time.Time
	ThreadIDs    []string
	Jobs         []AIBridgeJob
	FilesEnabled bool
}
