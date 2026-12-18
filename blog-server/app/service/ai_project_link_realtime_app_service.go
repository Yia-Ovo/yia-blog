package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"time"
)

// ConfigureRealtimeHub 可选装配实时通知；未装配时 M1 轮询用例保持原行为。
func (s *AIProjectLinkAppService) ConfigureRealtimeHub(hub repo.AIProjectLinkRealtimeHub) {
	s.realtime = hub
}

type AIProjectLinkRealtimeDeviceCommand struct {
	Token, LinkID, InstanceID string
	SwitchEpoch               uint64
}

type AIProjectLinkApprovalCommand struct {
	AdminID                              uint64
	LinkID, ApprovalID, Decision, Reason string
}

type AIProjectLinkRealtimeSnapshot struct {
	Link             do.ProjectLink
	PendingApprovals []do.ProjectLinkApproval
}

func (s *AIProjectLinkAppService) requireRealtime() error {
	if s.realtime == nil {
		return common.ServerErr.WithMsg("项目实时通道尚未配置。")
	}
	return nil
}

// withRealtimeDevice 在旧设备仓储和 M1 状态中只读核验身份，回调只操作内存 Hub。
func (s *AIProjectLinkAppService) withRealtimeDevice(ctx context.Context, cmd AIProjectLinkRealtimeDeviceCommand, apply func(*do.ProjectLinkState, do.AIAccess, do.ProjectLinkRealtimeBinding) error) error {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return err
	}
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		binding, e := s.domain.ValidateRealtimeBinding(st, access, deviceID, cmd.LinkID, cmd.InstanceID, cmd.SwitchEpoch)
		if e != nil {
			return e
		}
		if apply != nil {
			if e = apply(st, access, binding); e != nil {
				return e
			}
		}
		return errProjectLinkBridgeReadOnly
	})
	if errors.Is(err, errProjectLinkBridgeReadOnly) {
		return nil
	}
	return projectLinkStorageError(err)
}

func (s *AIProjectLinkAppService) OpenDeviceRealtime(ctx context.Context, cmd AIProjectLinkRealtimeDeviceCommand) (repo.ProjectLinkRealtimeSession, error) {
	if err := s.requireRealtime(); err != nil {
		return nil, err
	}
	var session repo.ProjectLinkRealtimeSession
	err := s.withRealtimeDevice(ctx, cmd, func(_ *do.ProjectLinkState, _ do.AIAccess, binding do.ProjectLinkRealtimeBinding) error {
		var e error
		session, e = s.realtime.ConnectDevice(binding)
		return e
	})
	return session, err
}

func (s *AIProjectLinkAppService) CheckDeviceRealtime(ctx context.Context, cmd AIProjectLinkRealtimeDeviceCommand) error {
	return s.withRealtimeDevice(ctx, cmd, func(_ *do.ProjectLinkState, _ do.AIAccess, binding do.ProjectLinkRealtimeBinding) error {
		if s.realtime == nil {
			return nil
		}
		return s.realtime.Update(binding.AdminID, binding.LinkID, func(_ *do.ProjectLinkRealtimeState) error { return nil })
	})
}

// ReceiveRealtimeEvent 在 M1 原子核验后发送有界内存通知，网络读写由连接处理者在锁外完成。
func (s *AIProjectLinkAppService) ReceiveRealtimeEvent(ctx context.Context, cmd AIProjectLinkRealtimeDeviceCommand, event do.ProjectLinkRealtimeEvent, sources ...repo.ProjectLinkRealtimeSession) error {
	if err := s.requireRealtime(); err != nil {
		return err
	}
	return s.receiveRealtimeEvent(ctx, cmd, event, nil, sources...)
}

func (s *AIProjectLinkAppService) receiveRealtimeEvent(ctx context.Context, cmd AIProjectLinkRealtimeDeviceCommand, event do.ProjectLinkRealtimeEvent, cache *realtimeDeviceCache, sources ...repo.ProjectLinkRealtimeSession) error {
	now := s.currentTime()
	var approval *do.ProjectLinkApproval
	apply := func(st *do.ProjectLinkState, access do.AIAccess, binding do.ProjectLinkRealtimeBinding) error {
		if len(sources) > 0 && sources[0] != nil {
			select {
			case <-sources[0].Done():
				return common.Errno{Code: 409, Msg: "实时连接已被替换。"}
			default:
			}
		}
		if e := s.domain.ValidateRealtimeEvent(binding, event, now); e != nil {
			return e
		}
		if e := s.domain.ValidateRealtimeRequest(st, access, binding, event); e != nil {
			return e
		}
		if event.Type == "approval_request" {
			if e := s.realtime.Update(access.AdminID, cmd.LinkID, func(rt *do.ProjectLinkRealtimeState) error {
				var e error
				approval, e = s.domain.CreateRealtimeApproval(rt, binding, event, now)
				return e
			}); e != nil {
				return e
			}
		}
		if event.Type == "ping" {
			s.realtime.PublishDevice(access.AdminID, do.ProjectLinkRealtimeEvent{Type: "pong", LinkID: cmd.LinkID, SwitchEpoch: cmd.SwitchEpoch, TS: now})
		} else if event.Type != "writer_state" {
			if approval != nil && approval.Status != do.ProjectLinkApprovalPending {
				s.publishApproval(*approval)
			} else {
				s.realtime.PublishSubscribers(access.AdminID, event)
			}
		}
		if cache != nil && cache.checked.IsZero() && event.Type == "stream_delta" {
			cache.state = *st
			cache.state.Links = append([]do.ProjectLink(nil), st.Links...)
			cache.state.Inputs = append([]do.ProjectLinkInput(nil), st.Inputs...)
			cache.access = access
			cache.binding = binding
		}
		return nil
	}
	var err error
	if cache != nil && event.Type == "stream_delta" && !cache.checked.IsZero() && time.Since(cache.checked) < s.RealtimeRecheckInterval() {
		err = apply(&cache.state, cache.access, cache.binding)
	} else {
		if cache != nil {
			cache.checked = time.Time{}
		}
		err = s.withRealtimeDevice(ctx, cmd, apply)
		if cache != nil && err == nil && event.Type == "stream_delta" {
			cache.checked = time.Now()
		}
	}
	if err != nil {
		return err
	}
	if event.Type == "ping" {
		return nil
	}
	if event.Type == "writer_state" {
		_, err = s.Heartbeat(ctx, AIProjectLinkHeartbeatCommand{Token: cmd.Token, LinkID: cmd.LinkID, InstanceID: cmd.InstanceID, SwitchEpoch: cmd.SwitchEpoch, WriterState: event.WriterState})
		return err
	}
	return nil
}

func (s *AIProjectLinkAppService) RealtimeSnapshot(ctx context.Context, adminID uint64, linkID string) (*AIProjectLinkRealtimeSnapshot, error) {
	if err := s.requireRealtime(); err != nil {
		return nil, err
	}
	detail, err := s.GetLinkDetail(ctx, AIProjectLinkDetailCommand{AdminID: adminID, LinkID: linkID})
	if err != nil {
		return nil, err
	}
	result := &AIProjectLinkRealtimeSnapshot{Link: detail.Link, PendingApprovals: []do.ProjectLinkApproval{}}
	var expired []do.ProjectLinkApproval
	err = s.realtime.Update(adminID, linkID, func(st *do.ProjectLinkRealtimeState) error {
		previous := make(map[string]string, len(st.Approvals))
		for _, a := range st.Approvals {
			previous[a.ApprovalID] = a.Status
		}
		result.PendingApprovals = s.domain.PendingRealtimeApprovals(st, s.currentTime())
		for _, a := range st.Approvals {
			if a.Status == do.ProjectLinkApprovalExpired && previous[a.ApprovalID] == do.ProjectLinkApprovalPending {
				expired = append(expired, a)
			}
		}
		return nil
	})
	for _, a := range expired {
		s.publishApproval(a)
	}
	return result, projectLinkStorageError(err)
}

func (s *AIProjectLinkAppService) SubscribeRealtime(ctx context.Context, adminID uint64, linkID string) (repo.ProjectLinkRealtimeSession, *AIProjectLinkRealtimeSnapshot, error) {
	if err := s.requireRealtime(); err != nil {
		return nil, nil, err
	}
	// 先通过领域规则核验，再订阅；订阅后读取快照，期间的事件会进入有界队列。
	if _, err := s.GetLinkDetail(ctx, AIProjectLinkDetailCommand{AdminID: adminID, LinkID: linkID}); err != nil {
		return nil, nil, err
	}
	session, err := s.realtime.Subscribe(adminID, linkID)
	if err != nil {
		return nil, nil, projectLinkStorageError(err)
	}
	snapshot, err := s.RealtimeSnapshot(ctx, adminID, linkID)
	if err != nil {
		session.Close()
		return nil, nil, err
	}
	return session, snapshot, nil
}

func (s *AIProjectLinkAppService) DecideApproval(ctx context.Context, cmd AIProjectLinkApprovalCommand) (*do.ProjectLinkApproval, error) {
	if err := s.requireRealtime(); err != nil {
		return nil, err
	}
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	var result *do.ProjectLinkApproval
	var decisionErr error
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		e := s.realtime.Update(access.AdminID, cmd.LinkID, func(rt *do.ProjectLinkRealtimeState) error {
			// 当前绑定和审批生命周期均由 Domain 在 M1 的原子核验窗口内检查。
			result, decisionErr = s.domain.DecideRealtimeApprovalForRequest(st, rt, access, cmd.LinkID, cmd.ApprovalID, cmd.Decision, cmd.Reason, s.currentTime())
			return nil // 保留超时 expired 变更，同时在外层返回领域冲突。
		})
		if e != nil {
			return e
		}
		if decisionErr == nil && result != nil {
			s.publishApproval(*result)
		}
		return errProjectLinkBridgeReadOnly
	})
	if !errors.Is(err, errProjectLinkBridgeReadOnly) {
		return nil, projectLinkStorageError(err)
	}
	if decisionErr != nil {
		return nil, decisionErr
	}
	return result, nil
}

func (s *AIProjectLinkAppService) publishApproval(a do.ProjectLinkApproval) {
	if s.realtime == nil {
		return
	}
	event := do.ProjectLinkRealtimeEvent{Type: "approval_decision", LinkID: a.LinkID, SwitchEpoch: a.SwitchEpoch, TS: s.currentTime(), RequestID: a.RequestID, ApprovalID: a.ApprovalID, Decision: a.Decision, Reason: a.Reason, ExpiresAt: a.ExpiresAt}
	s.realtime.PublishDevice(a.AdminID, event)
	event.Type = "approval_resolved"
	s.realtime.PublishSubscribers(a.AdminID, event)
}

func (s *AIProjectLinkAppService) notifyRealtime(adminID uint64, linkID string, epoch uint64, typ, requestID, writer, stage string, wake bool, handoff ...do.ProjectLinkHandoff) {
	if s.realtime == nil {
		return
	}
	event := do.ProjectLinkRealtimeEvent{Type: typ, LinkID: linkID, SwitchEpoch: epoch, TS: s.currentTime(), RequestID: requestID, WriterState: writer, Stage: stage}
	if len(handoff) > 0 {
		event.HandoffID = handoff[0].HandoffID
		event.ToSessionID = handoff[0].ToSessionID
	}
	if wake {
		s.realtime.PublishDevice(adminID, event)
	}
	s.realtime.PublishSubscribers(adminID, event)
}

func (s *AIProjectLinkAppService) notifyRealtimeDisabled(link do.ProjectLink) {
	s.notifyRealtime(link.AdminID, link.LinkID, link.SwitchEpoch, "writer_state", "", link.WriterState, "", true)
	if s.realtime != nil {
		s.realtime.DisconnectDevice(link.AdminID, link.LinkID, link.SwitchEpoch)
	}
}

// ConfigureRealtimeRecheckInterval 配置仅用于流式正文的复核窗口，零值强制逐帧即时复核。
func (s *AIProjectLinkAppService) ConfigureRealtimeRecheckInterval(interval time.Duration) {
	if interval < 0 {
		interval = 0
	}
	s.realtimeRecheck.Store(int64(interval) + 1)
}
func (s *AIProjectLinkAppService) RealtimeRecheckInterval() time.Duration {
	value := s.realtimeRecheck.Load()
	if value == 0 {
		return time.Second
	}
	return time.Duration(value - 1)
}

type realtimeDeviceCache struct {
	checked time.Time
	state   do.ProjectLinkState
	access  do.AIAccess
	binding do.ProjectLinkRealtimeBinding
}

// NewRealtimeReceiver 为单条 WS 连接创建独立复核缓存，返回函数必须串行调用。
func (s *AIProjectLinkAppService) NewRealtimeReceiver(cmd AIProjectLinkRealtimeDeviceCommand, source repo.ProjectLinkRealtimeSession) func(context.Context, do.ProjectLinkRealtimeEvent) error {
	cache := &realtimeDeviceCache{}
	return func(ctx context.Context, event do.ProjectLinkRealtimeEvent) error {
		return s.receiveRealtimeEvent(ctx, cmd, event, cache, source)
	}
}
