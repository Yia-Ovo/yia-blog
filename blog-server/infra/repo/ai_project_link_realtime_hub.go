package repo

import (
	"blog-server/common"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"sync"
	"time"
)

const (
	projectLinkRealtimeQueueSize      = 64
	projectLinkRealtimeMaxBuckets     = 256
	projectLinkRealtimeMaxSubscribers = 512
	projectLinkRealtimeMaxPerLink     = 32
	projectLinkRealtimeMaxApprovals   = 64
	// 覆盖 M1 一次运行窗口，避免审批编号过早删除后在同一运行中被重复使用。
	projectLinkRealtimeRetention     = 20 * time.Minute
	projectLinkRealtimeIdleRetention = 10 * time.Minute
)

type projectLinkRealtimeKey struct {
	adminID uint64
	linkID  string
}

type projectLinkRealtimeBucket struct {
	state       do.ProjectLinkRealtimeState
	device      *projectLinkRealtimeSession
	subscribers map[*projectLinkRealtimeSession]struct{}
	touchedAt   time.Time
}

// AIProjectLinkRealtimeHub 只管理本进程内有界的实时连接和审批表，不访问网络或磁盘。
// 不运行后台循环；每次访问时清理过期审批及无连接的闲置桶。
type AIProjectLinkRealtimeHub struct {
	mu          sync.Mutex
	buckets     map[projectLinkRealtimeKey]*projectLinkRealtimeBucket
	subscribers int
	now         func() time.Time
}

// NewAIProjectLinkRealtimeHub 创建独立实时 Hub，不改变 M1 文件仓储和轮询链路。
func NewAIProjectLinkRealtimeHub() *AIProjectLinkRealtimeHub {
	return &AIProjectLinkRealtimeHub{
		buckets: make(map[projectLinkRealtimeKey]*projectLinkRealtimeBucket),
		now:     time.Now,
	}
}

type projectLinkRealtimeSession struct {
	hub    *AIProjectLinkRealtimeHub
	key    projectLinkRealtimeKey
	device bool
	events chan do.ProjectLinkRealtimeEvent
	done   chan struct{}
	closed bool // 与发送及 channel 关闭共用 Hub.mu，防止 send-on-closed-channel。
}

func (s *projectLinkRealtimeSession) Events() <-chan do.ProjectLinkRealtimeEvent { return s.events }
func (s *projectLinkRealtimeSession) Done() <-chan struct{}                      { return s.done }
func (s *projectLinkRealtimeSession) Close() {
	if s == nil || s.hub == nil {
		return
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.closeSessionLocked(s)
}

func (h *AIProjectLinkRealtimeHub) timeLocked() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func realtimeStateCopy(state do.ProjectLinkRealtimeState) do.ProjectLinkRealtimeState {
	state.Approvals = append([]do.ProjectLinkApproval(nil), state.Approvals...)
	return state
}

func (h *AIProjectLinkRealtimeHub) closeSessionLocked(s *projectLinkRealtimeSession) {
	if s.closed {
		return
	}
	s.closed = true
	close(s.done)
	close(s.events)
	if bucket := h.buckets[s.key]; bucket != nil {
		if s.device {
			// 被替换的旧连接关闭时，不能撤销已登记的新连接。
			if bucket.device == s {
				bucket.device = nil
			}
		} else if _, found := bucket.subscribers[s]; found {
			delete(bucket.subscribers, s)
			h.subscribers--
		}
		bucket.touchedAt = h.timeLocked()
	}
}

func (h *AIProjectLinkRealtimeHub) sendLocked(s *projectLinkRealtimeSession, event do.ProjectLinkRealtimeEvent) {
	if s == nil || s.closed {
		return
	}
	select {
	case s.events <- event:
	default:
		// 慢消费者只断开自身，任何广播都不会等待网络读写或其他订阅者。
		h.closeSessionLocked(s)
	}
}

func (h *AIProjectLinkRealtimeHub) broadcastLocked(bucket *projectLinkRealtimeBucket, event do.ProjectLinkRealtimeEvent) {
	for subscriber := range bucket.subscribers {
		h.sendLocked(subscriber, event)
	}
}

func (h *AIProjectLinkRealtimeHub) expireApprovalLocked(bucket *projectLinkRealtimeBucket, index int, now time.Time) {
	approval := &bucket.state.Approvals[index]
	event := approval.Expire(now, "审批已失效，未授权执行。")
	if event.Type == "" {
		return
	}
	h.broadcastLocked(bucket, event)
	if bucket.state.Binding.SwitchEpoch == approval.SwitchEpoch && bucket.state.Binding.InstanceID == approval.InstanceID {
		event.Type = "approval_decision"
		h.sendLocked(bucket.device, event)
	}
}

func (h *AIProjectLinkRealtimeHub) cleanupLocked(now time.Time) {
	for key, bucket := range h.buckets {
		for index := range bucket.state.Approvals {
			approval := &bucket.state.Approvals[index]
			if approval.IsExpired(now) {
				h.expireApprovalLocked(bucket, index, now)
			}
		}
		retained := bucket.state.Approvals[:0]
		for _, approval := range bucket.state.Approvals {
			if approval.CanPrune(now, projectLinkRealtimeRetention) {
				continue
			}
			retained = append(retained, approval)
		}
		bucket.state.Approvals = retained
		if bucket.device == nil && len(bucket.subscribers) == 0 && len(retained) == 0 && !bucket.touchedAt.Add(projectLinkRealtimeIdleRetention).After(now) {
			delete(h.buckets, key)
		}
	}
}

func (h *AIProjectLinkRealtimeHub) bucketLocked(key projectLinkRealtimeKey, now time.Time) (*projectLinkRealtimeBucket, error) {
	if key.adminID == 0 || key.linkID == "" {
		return nil, common.ParamErr
	}
	if h.buckets == nil {
		h.buckets = make(map[projectLinkRealtimeKey]*projectLinkRealtimeBucket)
	}
	if bucket := h.buckets[key]; bucket != nil {
		bucket.touchedAt = now
		return bucket, nil
	}
	if len(h.buckets) >= projectLinkRealtimeMaxBuckets {
		return nil, common.Errno{Code: 429, Msg: "实时连接容量已满，请稍后重试。"}
	}
	bucket := &projectLinkRealtimeBucket{subscribers: make(map[*projectLinkRealtimeSession]struct{}), touchedAt: now}
	h.buckets[key] = bucket
	return bucket, nil
}

func (h *AIProjectLinkRealtimeHub) newSessionLocked(key projectLinkRealtimeKey, device bool) *projectLinkRealtimeSession {
	return &projectLinkRealtimeSession{hub: h, key: key, device: device, events: make(chan do.ProjectLinkRealtimeEvent, projectLinkRealtimeQueueSize), done: make(chan struct{})}
}

// ConnectDevice 替换同一绑定的旧连接；低 epoch 不能覆盖已知的新写者。
// 当前实例身份是否属于 M1 活跃绑定由 Domain 在调用前校验。
func (h *AIProjectLinkRealtimeHub) ConnectDevice(binding do.ProjectLinkRealtimeBinding) (domainrepo.ProjectLinkRealtimeSession, error) {
	if h == nil || binding.AdminID == 0 || binding.LinkID == "" || binding.DeviceID == "" || binding.InstanceID == "" || binding.SwitchEpoch == 0 {
		return nil, common.ParamErr
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	h.cleanupLocked(now)
	key := projectLinkRealtimeKey{binding.AdminID, binding.LinkID}
	bucket, err := h.bucketLocked(key, now)
	if err != nil {
		return nil, err
	}
	if binding.SwitchEpoch < bucket.state.Binding.SwitchEpoch {
		return nil, common.Errno{Code: 409, Msg: "实时连接版本已过期。"}
	}
	if bucket.device != nil {
		h.closeSessionLocked(bucket.device)
	}
	if bucket.state.Binding != binding {
		for index := range bucket.state.Approvals {
			h.expireApprovalLocked(bucket, index, now)
		}
	}
	bucket.state.Binding = binding
	bucket.device = h.newSessionLocked(key, true)
	return bucket.device, nil
}

// Subscribe 每个标签页拥有独立的有界 channel；无需在线设备也可订阅 M1 状态通知。
func (h *AIProjectLinkRealtimeHub) Subscribe(adminID uint64, linkID string) (domainrepo.ProjectLinkRealtimeSession, error) {
	if h == nil {
		return nil, common.ServerErr
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	h.cleanupLocked(now)
	key := projectLinkRealtimeKey{adminID, linkID}
	bucket, err := h.bucketLocked(key, now)
	if err != nil {
		return nil, err
	}
	if len(bucket.subscribers) >= projectLinkRealtimeMaxPerLink || h.subscribers >= projectLinkRealtimeMaxSubscribers {
		return nil, common.Errno{Code: 429, Msg: "实时订阅容量已满，请稍后重试。"}
	}
	session := h.newSessionLocked(key, false)
	bucket.subscribers[session] = struct{}{}
	h.subscribers++
	return session, nil
}

// Update 深拷贝审批表后原子应用领域回调；错误不提交半状态。
// 过期清理由 Hub 独立保留，不会因随后返回的冲突错误回滚 expired 状态。
func (h *AIProjectLinkRealtimeHub) Update(adminID uint64, linkID string, change func(*do.ProjectLinkRealtimeState) error) error {
	if h == nil {
		return common.ServerErr
	}
	if change == nil {
		return common.ParamErr
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	h.cleanupLocked(now)
	bucket, err := h.bucketLocked(projectLinkRealtimeKey{adminID, linkID}, now)
	if err != nil {
		return err
	}
	state := realtimeStateCopy(bucket.state)
	if err := change(&state); err != nil {
		return err
	}
	if state.Binding != bucket.state.Binding {
		return common.PermissionErr.WithMsg("审批更新不能修改实时连接身份。")
	}
	if len(state.Approvals) > projectLinkRealtimeMaxApprovals {
		return common.Errno{Code: 429, Msg: "待审批表容量已满，请稍后重试。"}
	}
	// 回调保留了指针也无法在返回后改写 Hub 的切片。
	bucket.state = realtimeStateCopy(state)
	return nil
}

// PublishDevice 非阻塞通知当前电脑连接，未上线或没有连接时静默丢弃。
func (h *AIProjectLinkRealtimeHub) PublishDevice(adminID uint64, event do.ProjectLinkRealtimeEvent) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	h.cleanupLocked(now)
	if bucket := h.buckets[projectLinkRealtimeKey{adminID, event.LinkID}]; bucket != nil {
		bucket.touchedAt = now
		if event.SwitchEpoch == 0 || event.SwitchEpoch == bucket.state.Binding.SwitchEpoch {
			h.sendLocked(bucket.device, event)
		}
	}
}

// PublishSubscribers 将事件广播给同一所有者的全部标签页，慢读者不会阻塞广播。
func (h *AIProjectLinkRealtimeHub) PublishSubscribers(adminID uint64, event do.ProjectLinkRealtimeEvent) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	h.cleanupLocked(now)
	if bucket := h.buckets[projectLinkRealtimeKey{adminID, event.LinkID}]; bucket != nil {
		bucket.touchedAt = now
		h.broadcastLocked(bucket, event)
	}
}

// DisconnectDevice 解除指定版本连接并让未决审批 fail-closed；缺省版本兼容原调用。
// 旧 epoch 的停写回执迟到时不能撤销新写者的连接或审批。
func (h *AIProjectLinkRealtimeHub) DisconnectDevice(adminID uint64, linkID string, expectedEpoch ...uint64) {
	if h == nil || len(expectedEpoch) > 1 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := projectLinkRealtimeKey{adminID, linkID}
	if len(expectedEpoch) == 1 {
		bucket := h.buckets[key]
		if bucket == nil || bucket.state.Binding.SwitchEpoch != expectedEpoch[0] {
			return
		}
	}
	now := h.timeLocked()
	h.cleanupLocked(now)
	if bucket := h.buckets[key]; bucket != nil {
		for index := range bucket.state.Approvals {
			h.expireApprovalLocked(bucket, index, now)
		}
		if bucket.device != nil {
			h.closeSessionLocked(bucket.device)
		}
	}
}

var _ domainrepo.AIProjectLinkRealtimeHub = (*AIProjectLinkRealtimeHub)(nil)
var _ domainrepo.ProjectLinkRealtimeSession = (*projectLinkRealtimeSession)(nil)
