package repo

import (
	"blog-server/domain/do"
	"testing"
)

func TestAIStreamHubSnapshotBroadcastAndSlowSubscriberEviction(t *testing.T) {
	hub := NewAIStreamHub()
	hub.Start(1, "conv-stream-0001", "req-stream-0001", "gemini")
	hub.PublishDelta(1, "conv-stream-0001", "req-stream-0001", "gemini", "已生成前缀")

	sub, snap, err := hub.Subscribe(1, "conv-stream-0001")
	if err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}
	defer sub.Close()
	if !snap.Active || snap.Content != "已生成前缀" || snap.ModelKey != "gemini" {
		t.Fatalf("unexpected reconnect snapshot: %+v", snap)
	}

	hub.PublishStatus(1, "conv-stream-0001", "req-stream-0001", "cc", "正在切换备用通道…")
	hub.PublishDelta(1, "conv-stream-0001", "req-stream-0001", "cc", "后续正文")
	hub.Finish(1, "conv-stream-0001", "req-stream-0001", "cc", false, "")

	ev1 := <-sub.Events()
	ev2 := <-sub.Events()
	ev3 := <-sub.Events()
	if ev1.Type != do.AIStreamEventStatus || ev1.ModelKey != "cc" {
		t.Fatalf("unexpected status event: %+v", ev1)
	}
	if ev2.Type != do.AIStreamEventDelta || ev2.Delta != "后续正文" {
		t.Fatalf("unexpected delta event: %+v", ev2)
	}
	if ev3.Type != do.AIStreamEventDone {
		t.Fatalf("unexpected finish event: %+v", ev3)
	}

	// 慢消费者队列打满时只断开自身，不阻塞广播。
	slow, _, err := hub.Subscribe(1, "conv-stream-0002")
	if err != nil {
		t.Fatalf("Subscribe slow failed: %v", err)
	}
	hub.Start(1, "conv-stream-0002", "req-stream-0002", "default")
	for i := 0; i < aiStreamQueueSize+5; i++ {
		hub.PublishDelta(1, "conv-stream-0002", "req-stream-0002", "default", "x")
	}
	select {
	case <-slow.Done():
	default:
		t.Fatal("expected slow subscriber to be evicted without blocking")
	}
}
