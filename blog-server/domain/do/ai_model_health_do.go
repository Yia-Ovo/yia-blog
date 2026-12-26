package do

import "time"

// AIModelHealth 是单个已配置云模型通道的进程内健康快照，不保存凭据或问答内容。
// 零值表示尚未失败；探测租约与并发版本由 App 管理，不进入领域状态。
type AIModelHealth struct {
	ConsecutiveFailures uint8
	CooldownUntil       time.Time
}
