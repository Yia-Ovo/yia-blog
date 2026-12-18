package repo

import (
	"blog-server/common"
	"blog-server/domain/do"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func projectLinkHubBinding(epoch uint64, instance string) do.ProjectLinkRealtimeBinding {
	return do.ProjectLinkRealtimeBinding{AdminID: 1, LinkID: "link-000000000001", DeviceID: "device-000000001", InstanceID: instance, SwitchEpoch: epoch}
}

func expectProjectLinkSessionClosed(t *testing.T, session interface{ Done() <-chan struct{} }) {
	t.Helper()
	select {
	case <-session.Done():
	default:
		t.Fatal("session is still open")
	}
}

func TestAIProjectLinkRealtimeHubReplacesEpochAndInstance(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	first, err := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := hub.ConnectDevice(projectLinkHubBinding(2, "instance-first"))
	if err != nil {
		t.Fatal(err)
	}
	expectProjectLinkSessionClosed(t, first)
	if stale, err := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first")); stale != nil || err == nil {
		t.Fatal("old epoch replaced the current connection")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != 409 {
		t.Fatalf("unexpected stale error: %v", err)
	}
	third, err := hub.ConnectDevice(projectLinkHubBinding(2, "instance-new"))
	if err != nil {
		t.Fatal(err)
	}
	expectProjectLinkSessionClosed(t, second)
	first.Close()
	second.Close()
	hub.PublishDevice(1, do.ProjectLinkRealtimeEvent{Type: "input_queued", LinkID: "link-000000000001", SwitchEpoch: 2})
	select {
	case event := <-third.Events():
		if event.Type != "input_queued" {
			t.Fatalf("wrong wake event: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("closing old connection removed the new one")
	}
	third.Close()
	third.Close()
	expectProjectLinkSessionClosed(t, third)
}

func TestAIProjectLinkRealtimeHubBroadcastAndSlowSubscriber(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	fast, _ := hub.Subscribe(1, "link-000000000001")
	slow, _ := hub.Subscribe(1, "link-000000000001")
	otherOwner, _ := hub.Subscribe(2, "link-000000000001")
	defer fast.Close()
	defer slow.Close()
	defer otherOwner.Close()
	for i := 0; i <= projectLinkRealtimeQueueSize; i++ {
		event := do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: "link-000000000001", Delta: fmt.Sprint(i)}
		hub.PublishSubscribers(1, event)
		select {
		case got := <-fast.Events():
			if got.Delta != event.Delta {
				t.Fatal("fast subscriber did not receive ordered broadcast")
			}
		case <-time.After(time.Second):
			t.Fatal("slow reader blocked fast subscriber")
		}
	}
	expectProjectLinkSessionClosed(t, slow)
	select {
	case <-fast.Done():
		t.Fatal("slow reader closed other subscriber")
	default:
	}
	select {
	case <-otherOwner.Events():
		t.Fatal("another owner received the event")
	default:
	}
}

func TestAIProjectLinkRealtimeHubDeviceBackpressureAndEpochFiltering(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	device, _ := hub.ConnectDevice(projectLinkHubBinding(2, "instance-first"))
	hub.PublishDevice(1, do.ProjectLinkRealtimeEvent{Type: "approval_decision", LinkID: "link-000000000001", SwitchEpoch: 1})
	select {
	case <-device.Events():
		t.Fatal("stale epoch reached current device")
	default:
	}
	for i := 0; i <= projectLinkRealtimeQueueSize; i++ {
		hub.PublishDevice(1, do.ProjectLinkRealtimeEvent{Type: "input_queued", LinkID: "link-000000000001", SwitchEpoch: 2})
	}
	expectProjectLinkSessionClosed(t, device)
}

func TestAIProjectLinkRealtimeHubUpdateCopiesAndRollsBackError(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	device, _ := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	defer device.Close()
	var saved *do.ProjectLinkRealtimeState
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		state.Approvals = []do.ProjectLinkApproval{{ApprovalID: "approval-first", Status: "resolved", ResolvedAt: time.Now()}}
		saved = state
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved.Approvals[0].ApprovalID = "mutated-after-return"
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].ApprovalID != "approval-first" {
			t.Fatal("callback retained a pointer into Hub state")
		}
		state.Approvals[0].ApprovalID = "failed-update"
		return errors.New("rollback")
	}); err == nil {
		t.Fatal("expected failed update")
	}
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].ApprovalID != "approval-first" {
			t.Fatal("failed callback modified Hub state")
		}
		state.Binding.SwitchEpoch++
		return nil
	}); err == nil {
		t.Fatal("callback changed device identity")
	}
}

func TestAIProjectLinkRealtimeHubApprovalExpiryRetentionAndCapacity(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	now := time.Now().UTC()
	hub.now = func() time.Time { return now }
	device, _ := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	subscriber, _ := hub.Subscribe(1, "link-000000000001")
	defer device.Close()
	defer subscriber.Close()
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		for i := 0; i < projectLinkRealtimeMaxApprovals; i++ {
			state.Approvals = append(state.Approvals, do.ProjectLinkApproval{
				ApprovalID: fmt.Sprintf("approval-%d", i), LinkID: state.Binding.LinkID,
				InstanceID: state.Binding.InstanceID, SwitchEpoch: state.Binding.SwitchEpoch,
				Status: "pending", ExpiresAt: now.Add(time.Minute),
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		state.Approvals = append(state.Approvals, do.ProjectLinkApproval{ApprovalID: "overflow"})
		return nil
	}); err == nil {
		t.Fatal("unbounded approval table accepted")
	}
	now = now.Add(time.Minute)
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if len(state.Approvals) != projectLinkRealtimeMaxApprovals || state.Approvals[0].Status != "expired" || state.Approvals[0].Decision != "deny" {
			t.Fatal("expired approvals were not retained fail-closed")
		}
		return common.Errno{Code: 409, Msg: "expired"}
	}); err == nil {
		t.Fatal("expected conflict")
	}
	if event := <-subscriber.Events(); event.Type != "approval_resolved" || event.Decision != "deny" {
		t.Fatalf("expiry was not broadcast: %+v", event)
	}
	now = now.Add(projectLinkRealtimeRetention - time.Second)
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if len(state.Approvals) != projectLinkRealtimeMaxApprovals {
			t.Fatal("decision history removed before retention")
		}
		return nil
	})
	now = now.Add(time.Second)
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if len(state.Approvals) != 0 {
			t.Fatal("decision history was not automatically cleaned")
		}
		return nil
	})
}

func TestAIProjectLinkRealtimeHubReconnectExpiresOldInstanceApprovals(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	oldDevice, _ := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		state.Approvals = []do.ProjectLinkApproval{{ApprovalID: "approval-first", LinkID: state.Binding.LinkID, InstanceID: state.Binding.InstanceID, SwitchEpoch: 1, Status: "pending", ExpiresAt: time.Now().Add(time.Minute)}}
		return nil
	})
	newDevice, err := hub.ConnectDevice(projectLinkHubBinding(1, "instance-second"))
	if err != nil {
		t.Fatal(err)
	}
	defer newDevice.Close()
	expectProjectLinkSessionClosed(t, oldDevice)
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].Status != "expired" || state.Approvals[0].Decision != "deny" {
			t.Fatal("new instance inherited live old approvals")
		}
		return nil
	})
}

func TestAIProjectLinkRealtimeHubConcurrentBroadcastCloseAndSubscribe(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	var group sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := 0; i < 20; i++ {
				session, err := hub.Subscribe(1, "link-000000000001")
				if err == nil {
					hub.PublishSubscribers(1, do.ProjectLinkRealtimeEvent{Type: "writer_state", LinkID: "link-000000000001"})
					session.Close()
					session.Close()
				}
			}
		}()
	}
	group.Wait()
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if hub.subscribers != 0 || len(hub.buckets[projectLinkRealtimeKey{1, "link-000000000001"}].subscribers) != 0 {
		t.Fatal("concurrent close leaked subscriber slots")
	}
}

func TestAIProjectLinkRealtimeHubLimitsAndIdleCleanup(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	now := time.Now()
	hub.now = func() time.Time { return now }
	for i := 0; i < projectLinkRealtimeMaxBuckets; i++ {
		session, err := hub.Subscribe(1, fmt.Sprintf("link-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		session.Close()
	}
	if _, err := hub.Subscribe(1, "overflow"); err == nil {
		t.Fatal("unbounded link buckets accepted")
	}
	now = now.Add(projectLinkRealtimeIdleRetention)
	session, err := hub.Subscribe(1, "after-idle-cleanup")
	if err != nil {
		t.Fatalf("idle buckets did not release capacity: %v", err)
	}
	session.Close()
	if _, err := hub.Subscribe(0, "invalid-owner"); err == nil {
		t.Fatal("zero owner accepted")
	}
	var nilHub *AIProjectLinkRealtimeHub
	nilHub.PublishDevice(1, do.ProjectLinkRealtimeEvent{})
	nilHub.PublishSubscribers(1, do.ProjectLinkRealtimeEvent{})
	nilHub.DisconnectDevice(1, "missing")
	if err := nilHub.Update(1, "missing", func(*do.ProjectLinkRealtimeState) error { return nil }); err == nil {
		t.Fatal("nil Hub update did not fail safely")
	}
}

func TestAIProjectLinkRealtimeHubPerLinkLimitAndDisconnectFailClosed(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	device, _ := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	var sessions []interface{ Close() }
	for i := 0; i < projectLinkRealtimeMaxPerLink; i++ {
		subscriber, err := hub.Subscribe(1, "link-000000000001")
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, subscriber)
	}
	defer func() {
		for _, session := range sessions {
			session.Close()
		}
	}()
	if _, err := hub.Subscribe(1, "link-000000000001"); err == nil {
		t.Fatal("unbounded per-link subscribers accepted")
	}
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		state.Approvals = []do.ProjectLinkApproval{{ApprovalID: "approval-first", LinkID: state.Binding.LinkID, InstanceID: state.Binding.InstanceID, SwitchEpoch: 1, Status: "pending", ExpiresAt: time.Now().Add(time.Minute)}}
		return nil
	})
	hub.DisconnectDevice(1, "link-000000000001")
	expectProjectLinkSessionClosed(t, device)
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].Status != "expired" || state.Approvals[0].Decision != "deny" {
			t.Fatal("disconnect left pending approval executable")
		}
		return nil
	})
}

func TestAIProjectLinkRealtimeHubLateDisconnectPreservesNewEpoch(t *testing.T) {
	hub := NewAIProjectLinkRealtimeHub()
	oldDevice, err := hub.ConnectDevice(projectLinkHubBinding(1, "instance-first"))
	if err != nil {
		t.Fatal(err)
	}
	newDevice, err := hub.ConnectDevice(projectLinkHubBinding(2, "instance-new"))
	if err != nil {
		t.Fatal(err)
	}
	defer newDevice.Close()
	expectProjectLinkSessionClosed(t, oldDevice)
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		state.Approvals = []do.ProjectLinkApproval{{
			ApprovalID: "approval-new", LinkID: state.Binding.LinkID, DeviceID: state.Binding.DeviceID,
			InstanceID: state.Binding.InstanceID, SwitchEpoch: 2, Status: "pending", ExpiresAt: time.Now().Add(time.Minute),
		}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	hub.DisconnectDevice(1, "link-000000000001", 1)
	select {
	case <-newDevice.Done():
		t.Fatal("late old-epoch disconnect closed the new connection")
	default:
	}
	if err := hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].Status != "pending" || state.Approvals[0].Decision != "" || !state.Approvals[0].ResolvedAt.IsZero() {
			t.Fatal("late old-epoch disconnect altered the new approval")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	hub.PublishDevice(1, do.ProjectLinkRealtimeEvent{Type: "input_queued", LinkID: "link-000000000001", SwitchEpoch: 2})
	select {
	case <-newDevice.Events():
	case <-time.After(time.Second):
		t.Fatal("new connection stopped receiving after a stale disconnect")
	}
	hub.DisconnectDevice(1, "link-000000000001", 2)
	expectProjectLinkSessionClosed(t, newDevice)
	_ = hub.Update(1, "link-000000000001", func(state *do.ProjectLinkRealtimeState) error {
		if state.Approvals[0].Status != "expired" || state.Approvals[0].Decision != "deny" {
			t.Fatal("current-epoch disconnect did not fail closed")
		}
		return nil
	})
}
