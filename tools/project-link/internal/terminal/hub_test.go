package terminal

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

func testBinding() state.Binding {
	return state.Binding{
		LinkID:          "lnk_termtest00000001",
		ProjectID:       "yia-blog",
		WorkspaceID:     "ws_termtest0001",
		WorkspaceLabel:  "yia-blog",
		Engine:          protocol.EngineCC,
		NativeSessionID: "03fab8d5-b43b-45e6-8368-3c7c9c75d874",
		InstanceID:      "inst_termtest0000001",
		Enabled:         true,
		SwitchEpoch:     1,
		WriterState:     protocol.WriterIdle,
		UpdatedAt:       time.Now().UTC(),
	}
}

func TestHubAuthDiscoveryAndMultiWindowFanout(t *testing.T) {
	dir := t.TempDir()
	binding := testBinding()

	store, err := state.NewStore(dir)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	if _, err := store.Update(func(st *state.LocalState) error {
		st.Bindings[binding.LinkID] = binding
		return nil
	}); err != nil {
		t.Fatalf("save binding: %v", err)
	}

	hub, err := NewHub(HubConfig{
		StateDir: dir,
		Binding:  binding,
		Submit: func(_ context.Context, content string) (SendResponse, error) {
			if strings.TrimSpace(content) == "" {
				return SendResponse{}, ErrInvalidInput
			}
			return SendResponse{RequestID: "req_term_0000000000000001", Status: protocol.InputQueued, QueueDepth: 1}, nil
		},
	})
	if err != nil {
		t.Fatalf("new hub: %v", err)
	}
	if err := hub.Start(); err != nil {
		t.Fatalf("start hub: %v", err)
	}
	defer func() { _ = hub.Close() }()

	// 1. Auto-discovery finds the active enabled binding's descriptor.
	desc, err := DiscoverDescriptor(dir, "")
	if err != nil {
		t.Fatalf("discover descriptor: %v", err)
	}
	if desc.LinkID != binding.LinkID || desc.Address != hub.Address() {
		t.Fatalf("unexpected descriptor: %+v", desc)
	}

	// 2. Unauthorized request is rejected with 401.
	resp, err := http.Get("http://" + desc.Address + pathStatus)
	if err != nil {
		t.Fatalf("unauth status request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without secret, got %d", resp.StatusCode)
	}

	// 3. Two independent terminal clients attach simultaneously and both receive fanout.
	c1, err := NewClient(*desc)
	if err != nil {
		t.Fatalf("new client 1: %v", err)
	}
	c2, err := NewClient(*desc)
	if err != nil {
		t.Fatalf("new client 2: %v", err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()

	var (
		mu   sync.Mutex
		ev1  []Event
		ev2  []Event
		rdy1 = make(chan struct{}, 1)
		rdy2 = make(chan struct{}, 1)
		fin2 = make(chan struct{}, 1)
	)
	go func() {
		_ = c1.Subscribe(ctx1, func(ev Event) {
			mu.Lock()
			ev1 = append(ev1, ev)
			mu.Unlock()
			if ev.Type == EventSnapshot {
				select {
				case rdy1 <- struct{}{}:
				default:
				}
			}
		})
	}()
	go func() {
		_ = c2.Subscribe(ctx2, func(ev Event) {
			mu.Lock()
			ev2 = append(ev2, ev)
			mu.Unlock()
			if ev.Type == EventSnapshot {
				select {
				case rdy2 <- struct{}{}:
				default:
				}
			}
			if ev.Type == EventTurnFinished {
				select {
				case fin2 <- struct{}{}:
				default:
				}
			}
		})
	}()

	select {
	case <-rdy1:
	case <-time.After(3 * time.Second):
		t.Fatal("client 1 snapshot timeout")
	}
	select {
	case <-rdy2:
	case <-time.After(3 * time.Second):
		t.Fatal("client 2 snapshot timeout")
	}

	// Close terminal window 1; hub & window 2 must remain completely healthy.
	cancel1()

	hub.PublishTurnStarted("mobile", "req_mob_000000000001", 9, 1, "手机来的题目")
	hub.PublishDelta("req_mob_000000000001", "实时")
	hub.PublishDelta("req_mob_000000000001", "流式回复")
	hub.PublishToolEvent("req_mob_000000000001", "Read", "README.md")
	hub.PublishTurnFinished("mobile", "req_mob_000000000001", 9, 1, "手机来的题目", protocol.InputCompleted, "实时流式回复", "ok", false)

	select {
	case <-fin2:
	case <-time.After(3 * time.Second):
		t.Fatal("client 2 did not receive turn_finished")
	}

	// 4. Newly attached window 3 gets recent turn history in snapshot.
	snap, err := c2.Status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(snap.RecentTurns) != 1 || snap.RecentTurns[0].Answer != "实时流式回复" || snap.RecentTurns[0].Source != "mobile" {
		t.Fatalf("unexpected recent turns: %+v", snap.RecentTurns)
	}
}

func TestClientSendAndWaitStreamsReply(t *testing.T) {
	dir := t.TempDir()
	binding := testBinding()
	var hub *Hub
	var err error
	hub, err = NewHub(HubConfig{
		StateDir: dir,
		Binding:  binding,
		Submit: func(_ context.Context, content string) (SendResponse, error) {
			reqID := "req_term_sendwait0000001"
			go func() {
				time.Sleep(20 * time.Millisecond)
				hub.PublishTurnStarted("terminal", reqID, 1, 1, content)
				hub.PublishDelta(reqID, "hello ")
				hub.PublishDelta(reqID, "world")
				hub.PublishTurnFinished("terminal", reqID, 1, 1, content, protocol.InputCompleted, "hello world", "ok", false)
			}()
			return SendResponse{RequestID: reqID, Status: protocol.InputQueued, QueueDepth: 1}, nil
		},
	})
	if err != nil {
		t.Fatalf("new hub: %v", err)
	}
	if err := hub.Start(); err != nil {
		t.Fatalf("start hub: %v", err)
	}
	defer func() { _ = hub.Close() }()

	desc, err := LoadDescriptor(dir, binding.LinkID)
	if err != nil {
		t.Fatalf("load descriptor: %v", err)
	}
	cli, err := NewClient(*desc)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	var out, errBuf bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := cli.SendAndWait(ctx, "测试一下", &out, &errBuf); err != nil {
		t.Fatalf("SendAndWait failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "hello world" {
		t.Fatalf("expected streamed output 'hello world', got %q", out.String())
	}
}
