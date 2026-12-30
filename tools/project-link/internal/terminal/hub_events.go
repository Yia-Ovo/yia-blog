package terminal

import (
	"strings"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// UpdateStatus 刷新绑定、写者状态与阻塞态，更新描述文件并广播 status_changed。
func (h *Hub) UpdateStatus(binding state.Binding, writerState string, uncertainBlocked bool) {
	h.mu.Lock()
	changed := h.binding.Engine != binding.Engine ||
		h.binding.SwitchEpoch != binding.SwitchEpoch ||
		h.binding.NativeSessionID != binding.NativeSessionID ||
		h.binding.WorkspaceLabel != binding.WorkspaceLabel
	h.binding = binding
	if writerState != "" {
		h.writerState = writerState
	}
	h.uncertain = uncertainBlocked
	if changed && h.listener != nil && !h.closed {
		_ = h.writeDescriptorLocked()
	}
	ev := Event{
		Type:             EventStatusChanged,
		TS:               h.cfg.Now().UTC(),
		SwitchEpoch:      binding.SwitchEpoch,
		WriterState:      h.writerState,
		UncertainBlocked: uncertainBlocked,
		Engine:           binding.Engine,
		NativeSessionID:  binding.NativeSessionID,
	}
	h.broadcastLocked(ev)
	h.mu.Unlock()
}

// PublishInputQueued 通知已连接终端有新输入进入统一串行队列。
func (h *Hub) PublishInputQueued(source, requestID, content string, queueDepth int) {
	h.mu.Lock()
	h.broadcastLocked(Event{
		Type:       EventInputQueued,
		TS:         h.cfg.Now().UTC(),
		Source:     source,
		RequestID:  requestID,
		Content:    content,
		QueueDepth: queueDepth,
	})
	h.mu.Unlock()
}

// PublishTurnStarted 标记某轮次（手机或终端）开始在唯一引擎上执行。
func (h *Hub) PublishTurnStarted(source, requestID string, sequence, epoch uint64, content string) {
	now := h.cfg.Now().UTC()
	h.mu.Lock()
	h.writerState = protocol.WriterRunning
	h.active = &ActiveTurn{
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		StartedAt:   now,
	}
	h.broadcastLocked(Event{
		Type:        EventTurnStarted,
		TS:          now,
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		WriterState: protocol.WriterRunning,
	})
	h.mu.Unlock()
}

// PublishDelta 广播流式文本增量给所有已附着终端并追加到在途快照缓冲。
func (h *Hub) PublishDelta(requestID, delta string) {
	if delta == "" {
		return
	}
	h.mu.Lock()
	if h.active != nil && h.active.RequestID == requestID {
		if len(h.active.LiveAnswer)+len(delta) <= maxLiveAnswerBytes {
			h.active.LiveAnswer += delta
		}
	}
	h.broadcastLocked(Event{
		Type:      EventStreamDelta,
		TS:        h.cfg.Now().UTC(),
		RequestID: requestID,
		Delta:     delta,
	})
	h.mu.Unlock()
}

// PublishToolEvent 广播工具执行状态给所有已附着终端。
func (h *Hub) PublishToolEvent(requestID, toolName, toolSummary string) {
	if strings.TrimSpace(toolName) == "" {
		return
	}
	h.mu.Lock()
	h.broadcastLocked(Event{
		Type:        EventToolEvent,
		TS:          h.cfg.Now().UTC(),
		RequestID:   requestID,
		ToolName:    toolName,
		ToolSummary: toolSummary,
	})
	h.mu.Unlock()
}

// PublishTurnFinished 记录已结束轮次并广播终态给所有已附着终端。
func (h *Hub) PublishTurnFinished(source, requestID string, sequence, epoch uint64, content, status, answer, message string, isUncertain bool) {
	now := h.cfg.Now().UTC()
	h.mu.Lock()
	startedAt := now
	if h.active != nil && h.active.RequestID == requestID {
		startedAt = h.active.StartedAt
		if answer == "" && h.active.LiveAnswer != "" {
			answer = h.active.LiveAnswer
		}
		h.active = nil
	}
	rec := TurnRecord{
		Source:      source,
		RequestID:   requestID,
		Sequence:    sequence,
		SwitchEpoch: epoch,
		Content:     content,
		Status:      status,
		Answer:      answer,
		Message:     message,
		StartedAt:   startedAt,
		FinishedAt:  now,
	}
	h.recent = append(h.recent, rec)
	if len(h.recent) > maxRecentTurns {
		h.recent = h.recent[len(h.recent)-maxRecentTurns:]
	}
	if isUncertain {
		h.uncertain = true
		h.writerState = protocol.WriterUncertain
	} else if !h.uncertain {
		h.writerState = protocol.WriterIdle
	}
	h.broadcastLocked(Event{
		Type:             EventTurnFinished,
		TS:               now,
		Source:           source,
		RequestID:        requestID,
		Sequence:         sequence,
		SwitchEpoch:      epoch,
		Content:          content,
		Status:           status,
		Answer:           answer,
		Message:          message,
		WriterState:      h.writerState,
		UncertainBlocked: h.uncertain,
	})
	h.mu.Unlock()
}

func (h *Hub) snapshot() StatusSnapshot {
	h.mu.Lock()
	statusFn := h.cfg.Status
	snap := h.snapshotLocked()
	h.mu.Unlock()
	if statusFn != nil {
		liveB, liveWS, liveUnc, liveDepth := statusFn()
		if liveB.LinkID != "" {
			snap.LinkID, snap.ProjectID, snap.WorkspaceLabel = liveB.LinkID, liveB.ProjectID, liveB.WorkspaceLabel
			snap.Engine, snap.NativeSessionID, snap.SwitchEpoch = liveB.Engine, liveB.NativeSessionID, liveB.SwitchEpoch
		}
		if liveWS != "" {
			snap.WriterState = liveWS
		}
		snap.UncertainBlocked, snap.QueueDepth = liveUnc, liveDepth
	}
	return snap
}

// snapshotLocked shares the same event boundary as subscriber registration.
func (h *Hub) snapshotLocked() StatusSnapshot {
	b := h.binding
	ws := h.writerState
	unc := h.uncertain
	recent := make([]TurnRecord, len(h.recent))
	copy(recent, h.recent)
	var active *ActiveTurn
	if h.active != nil {
		cp := *h.active
		active = &cp
	}
	return StatusSnapshot{
		LinkID:           b.LinkID,
		ProjectID:        b.ProjectID,
		WorkspaceLabel:   b.WorkspaceLabel,
		Engine:           b.Engine,
		NativeSessionID:  b.NativeSessionID,
		SwitchEpoch:      b.SwitchEpoch,
		WriterState:      ws,
		UncertainBlocked: unc,
		RecentTurns:      recent,
		ActiveTurn:       active,
	}
}
