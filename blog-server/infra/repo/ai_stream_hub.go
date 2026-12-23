package repo

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	aiStreamQueueSize          = 64
	aiStreamMaxBuckets         = 256
	aiStreamMaxSubscribers     = 512
	aiStreamMaxPerConversation = 16
	aiStreamIdleRetention      = 5 * time.Minute
)

type aiStreamKey struct {
	adminID        uint64
	conversationID string
}

type aiStreamBucket struct {
	requestID   string
	modelKey    string
	status      string
	active      bool
	content     strings.Builder
	contentSize int
	subscribers map[*aiStreamSubscription]struct{}
	touchedAt   time.Time
}

type aiStreamSubscription struct {
	hub    *AIStreamHub
	key    aiStreamKey
	events chan do.AIStreamEvent
	done   chan struct{}
	closed bool
}

func (s *aiStreamSubscription) Events() <-chan do.AIStreamEvent { return s.events }
func (s *aiStreamSubscription) Done() <-chan struct{}           { return s.done }
func (s *aiStreamSubscription) Close() {
	if s == nil || s.hub == nil {
		return
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.closeLocked(s)
}

// AIStreamHub 管理进程内严格内存有界的网页 AI 实时流式推送，不启动后台协程，不触碰磁盘或网络。
type AIStreamHub struct {
	mu          sync.Mutex
	buckets     map[aiStreamKey]*aiStreamBucket
	subscribers int
	now         func() time.Time
}

// NewAIStreamHub 创建有界内存流式 Hub。
func NewAIStreamHub() *AIStreamHub {
	return &AIStreamHub{
		buckets: make(map[aiStreamKey]*aiStreamBucket),
		now:     time.Now,
	}
}

func (h *AIStreamHub) timeLocked() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *AIStreamHub) cleanupLocked(now time.Time) {
	for key, b := range h.buckets {
		if !b.active && len(b.subscribers) == 0 && !b.touchedAt.Add(aiStreamIdleRetention).After(now) {
			delete(h.buckets, key)
		}
	}
}

func (h *AIStreamHub) closeLocked(sub *aiStreamSubscription) {
	if sub.closed {
		return
	}
	sub.closed = true
	close(sub.done)
	close(sub.events)
	if b := h.buckets[sub.key]; b != nil {
		if _, ok := b.subscribers[sub]; ok {
			delete(b.subscribers, sub)
			h.subscribers--
		}
		b.touchedAt = h.timeLocked()
	}
}

func (h *AIStreamHub) ensureBucketLocked(key aiStreamKey, now time.Time) (*aiStreamBucket, error) {
	if key.adminID == 0 || key.conversationID == "" {
		return nil, common.ParamErr
	}
	if b := h.buckets[key]; b != nil {
		b.touchedAt = now
		return b, nil
	}
	h.cleanupLocked(now)
	if len(h.buckets) >= aiStreamMaxBuckets {
		// 优先回收非活跃且无订阅者的最老桶，防止内存失界。
		var victim aiStreamKey
		var victimAt time.Time
		found := false
		for k, b := range h.buckets {
			if b.active || len(b.subscribers) > 0 {
				continue
			}
			if !found || b.touchedAt.Before(victimAt) {
				victim, victimAt, found = k, b.touchedAt, true
			}
		}
		if !found {
			return nil, common.Errno{Code: 429, Msg: "实时流通道繁忙，请稍后再试。"}
		}
		delete(h.buckets, victim)
	}
	b := &aiStreamBucket{
		subscribers: make(map[*aiStreamSubscription]struct{}),
		touchedAt:   now,
	}
	h.buckets[key] = b
	return b, nil
}

func (h *AIStreamHub) broadcastLocked(b *aiStreamBucket, ev do.AIStreamEvent) {
	for sub := range b.subscribers {
		if sub.closed {
			continue
		}
		select {
		case sub.events <- ev:
		default:
			// 慢消费者仅断开自身，绝不阻塞模型生成或其他订阅者。
			h.closeLocked(sub)
		}
	}
}

func (h *AIStreamHub) Subscribe(adminID uint64, conversationID string) (domainrepo.AIStreamSubscription, do.AIStreamSnapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	key := aiStreamKey{adminID: adminID, conversationID: conversationID}
	b, err := h.ensureBucketLocked(key, now)
	if err != nil {
		return nil, do.AIStreamSnapshot{}, err
	}
	if h.subscribers >= aiStreamMaxSubscribers || len(b.subscribers) >= aiStreamMaxPerConversation {
		return nil, do.AIStreamSnapshot{}, common.Errno{Code: 429, Msg: "实时连接数过多，请稍后再试。"}
	}
	sub := &aiStreamSubscription{
		hub:    h,
		key:    key,
		events: make(chan do.AIStreamEvent, aiStreamQueueSize),
		done:   make(chan struct{}),
	}
	b.subscribers[sub] = struct{}{}
	h.subscribers++
	b.touchedAt = now
	snapshot := do.AIStreamSnapshot{
		ConversationID: conversationID,
		RequestID:      b.requestID,
		ModelKey:       b.modelKey,
		Content:        b.content.String(),
		Status:         b.status,
		Active:         b.active,
	}
	return sub, snapshot, nil
}

func (h *AIStreamHub) Start(adminID uint64, conversationID, requestID, modelKey string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	b, err := h.ensureBucketLocked(aiStreamKey{adminID: adminID, conversationID: conversationID}, now)
	if err != nil {
		return
	}
	b.requestID = requestID
	b.modelKey = modelKey
	b.status = ""
	b.active = true
	b.content.Reset()
	b.contentSize = 0
	b.touchedAt = now
}

func (h *AIStreamHub) PublishDelta(adminID uint64, conversationID, requestID, modelKey, delta string) {
	if delta == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	b := h.buckets[aiStreamKey{adminID: adminID, conversationID: conversationID}]
	if b == nil || !b.active || b.requestID != requestID {
		return
	}
	if modelKey != "" {
		b.modelKey = modelKey
	}
	b.status = ""
	runes := utf8.RuneCountInString(delta)
	if b.contentSize+runes <= consts.AIAnswerMaxRunes {
		b.content.WriteString(delta)
		b.contentSize += runes
	}
	b.touchedAt = now
	h.broadcastLocked(b, do.AIStreamEvent{
		Type:           do.AIStreamEventDelta,
		ConversationID: conversationID,
		RequestID:      requestID,
		ModelKey:       b.modelKey,
		Delta:          delta,
		TS:             now,
	})
}

func (h *AIStreamHub) PublishStatus(adminID uint64, conversationID, requestID, modelKey, message string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	b := h.buckets[aiStreamKey{adminID: adminID, conversationID: conversationID}]
	if b == nil || !b.active || b.requestID != requestID {
		return
	}
	if modelKey != "" {
		b.modelKey = modelKey
	}
	b.status = message
	b.touchedAt = now
	h.broadcastLocked(b, do.AIStreamEvent{
		Type:           do.AIStreamEventStatus,
		ConversationID: conversationID,
		RequestID:      requestID,
		ModelKey:       b.modelKey,
		Message:        message,
		TS:             now,
	})
}

func (h *AIStreamHub) Finish(adminID uint64, conversationID, requestID, modelKey string, failed bool, message string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.timeLocked()
	b := h.buckets[aiStreamKey{adminID: adminID, conversationID: conversationID}]
	if b == nil || b.requestID != requestID {
		return
	}
	if modelKey != "" {
		b.modelKey = modelKey
	}
	b.active = false
	b.status = ""
	b.touchedAt = now
	typ := do.AIStreamEventDone
	if failed {
		typ = do.AIStreamEventError
	}
	h.broadcastLocked(b, do.AIStreamEvent{
		Type:           typ,
		ConversationID: conversationID,
		RequestID:      requestID,
		ModelKey:       b.modelKey,
		Message:        message,
		TS:             now,
	})
	b.content.Reset()
	b.contentSize = 0
}
