package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func newObservedAIGenerationTrace(cmd AISendCommand, conversation do.AIConversation, model string) (*aiGenerationTrace, *observer.ObservedLogs) {
	core, logs := observer.New(zap.DebugLevel)
	return newAIGenerationTrace(zap.New(core), cmd, conversation, model), logs
}

func assertAITraceFields(t *testing.T, entry observer.LoggedEntry, want map[string]any) {
	t.Helper()
	fields := entry.ContextMap()
	for key, value := range want {
		if fields[key] != value {
			t.Errorf("field %s = %#v, want %#v", key, fields[key], value)
		}
	}
}

func assertAITraceOmits(t *testing.T, logs *observer.ObservedLogs, secrets ...string) {
	t.Helper()
	for _, entry := range logs.All() {
		encoded, err := json.Marshal(entry.ContextMap())
		if err != nil {
			t.Fatal(err)
		}
		logged := entry.Message + string(encoded)
		for _, secret := range secrets {
			if strings.Contains(logged, secret) {
				t.Errorf("log event %q contains private value %q", entry.ContextMap()["event"], secret)
			}
		}
		for _, key := range []string{"content", "memory", "answer", "error", "url", "api_key", "key"} {
			if _, ok := entry.ContextMap()[key]; ok {
				t.Errorf("log event %q contains forbidden field %q", entry.ContextMap()["event"], key)
			}
		}
	}
}

func TestAIGenerationTraceRecordsMetadataWithoutPayload(t *testing.T) {
	const (
		content = "private-question-marker"
		memory  = "private-memory-marker"
		answer  = "private-answer-marker"
		url     = "https://private-provider.example/v1?api_key=sk-private-key-marker"
		key     = "sk-private-key-marker"
	)
	cmd := AISendCommand{
		AdminID: 42, RequestID: "request-000000001", ConversationID: "other-conversation-001",
		Content: content, ModelKey: consts.AIModelDefault,
		Attachments: []do.AIAttachment{{Name: key, Data: url}},
	}
	conversation := do.AIConversation{
		ID: "conversation-00001", ModelKey: consts.AIModelCC, Title: memory,
		Messages: []do.AIMessage{{Role: consts.AIRoleAssistant, Content: answer, Sources: []do.AISource{{Excerpt: memory}}}},
	}
	trace, logs := newObservedAIGenerationTrace(cmd, conversation, "claude-sonnet-4-6")
	trace.failure("model", time.Now(), errors.New("private-raw-error-marker: "+url))
	trace.modelElapsed = 1500 * time.Millisecond
	trace.finish(true, true, false, false)

	entries := logs.All()
	if len(entries) != 3 {
		t.Fatalf("got %d events, want started, stage_failed and finished", len(entries))
	}
	for _, entry := range entries {
		assertAITraceFields(t, entry, map[string]any{
			"request_id": cmd.RequestID, "conversation_id": conversation.ID,
			"model_key": consts.AIModelCC, "model": "claude-sonnet-4-6",
		})
		if !strings.HasPrefix(entry.Message, "[APP] ") {
			t.Errorf("missing app log prefix: %q", entry.Message)
		}
	}
	assertAITraceFields(t, entries[0], map[string]any{"event": "started"})
	assertAITraceFields(t, entries[1], map[string]any{"event": "stage_failed", "stage": "model", "error_kind": "internal"})
	assertAITraceFields(t, entries[2], map[string]any{"event": "finished", "outcome": "failed", "model_elapsed_ms": int64(1500)})
	if entries[0].Level != zap.InfoLevel {
		t.Errorf("start level = %v, want info", entries[0].Level)
	}
	assertAITraceOmits(t, logs, content, memory, answer, url, key, "private-raw-error-marker")
}

func TestAIGenerationTraceRedactsInvalidMetadata(t *testing.T) {
	for _, model := range []string{"https://private-model.example/v1?key=sk-model-secret", "model\nprivate-model-secret", strings.Repeat("m", 129)} {
		t.Run(model[:8], func(t *testing.T) {
			cmd := AISendCommand{RequestID: "request\nprivate-request-secret"}
			conversation := do.AIConversation{ID: "../../private-conversation-secret", ModelKey: "private-model-key-secret"}
			trace, logs := newObservedAIGenerationTrace(cmd, conversation, model)
			trace.failure("private-stage-secret", time.Now(), errors.New("private-error-secret"))
			trace.finish(false, true, false, false)
			for _, entry := range logs.All() {
				assertAITraceFields(t, entry, map[string]any{"request_id": "invalid", "conversation_id": "invalid", "model_key": "unknown", "model": "unknown"})
			}
			assertAITraceFields(t, logs.All()[1], map[string]any{"stage": "unknown"})
			assertAITraceOmits(t, logs, model, "private-request-secret", "private-conversation-secret", "private-model-key-secret", "private-stage-secret", "private-error-secret")
		})
	}
}

func TestAIGenerationTraceClassifiesSafeErrors(t *testing.T) {
	const secret = "private-error-detail-marker"
	tests := []struct {
		name       string
		err        error
		kind       string
		code       int64
		httpStatus int64
	}{
		{name: "provider timeout", err: &repo.AIModelError{Kind: repo.AIModelErrorTimeout}, kind: "timeout"},
		{name: "wrapped provider http", err: fmt.Errorf("%s: %w", secret, &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 429}), kind: "http_status", httpStatus: 429},
		{name: "invalid provider status", err: &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 999}, kind: "http_status"},
		{name: "unexpected status on timeout", err: &repo.AIModelError{Kind: repo.AIModelErrorTimeout, HTTPStatus: 429}, kind: "timeout"},
		{name: "unknown provider kind", err: &repo.AIModelError{Kind: secret, HTTPStatus: 429}, kind: "internal"},
		{name: "common error", err: common.Errno{Code: 16001, Msg: secret, ErrMsg: "https://private-error.example?key=sk-private-error-key"}, kind: "business", code: 16001},
		{name: "wrapped common error", err: fmt.Errorf("%s: %w", secret, common.ServerErr.WithMsg(secret).WithErr(errors.New("sk-private-error-key"))), kind: "business", code: 500},
		{name: "invalid common code", err: common.Errno{Code: -1, Msg: secret}, kind: "business"},
		{name: "context canceled", err: fmt.Errorf("%s: %w", secret, context.Canceled), kind: "canceled"},
		{name: "context deadline", err: fmt.Errorf("%s: %w", secret, context.DeadlineExceeded), kind: "timeout"},
		{name: "raw error", err: errors.New(secret), kind: "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trace, logs := newObservedAIGenerationTrace(AISendCommand{}, do.AIConversation{}, "gpt-6.1-sol")
			trace.failure("model", time.Now(), tt.err)
			entry := logs.All()[1]
			assertAITraceFields(t, entry, map[string]any{"event": "stage_failed", "stage": "model", "error_kind": tt.kind})
			fields := entry.ContextMap()
			for key, want := range map[string]int64{"error_code": tt.code, "provider_http_status": tt.httpStatus} {
				if want == 0 {
					if _, ok := fields[key]; ok {
						t.Errorf("unexpected %s field: %#v", key, fields[key])
					}
				} else if fields[key] != want {
					t.Errorf("%s = %#v, want %d", key, fields[key], want)
				}
			}
			assertAITraceOmits(t, logs, secret, "https://private-error.example", "sk-private-error-key")
		})
	}
}

func TestAIGenerationTraceFinishDistinguishesPersistenceAndSync(t *testing.T) {
	tests := []struct {
		name                          string
		failed, saved, shared, bridge bool
		outcome                       string
	}{
		{name: "completed", saved: true, outcome: "completed"},
		{name: "model failed but failure saved", failed: true, saved: true, outcome: "failed"},
		{name: "reply save failed", outcome: "save_failed"},
		{name: "model and save failed", failed: true, outcome: "save_failed"},
		{name: "shared pending", saved: true, shared: true, outcome: "saved_sync_pending"},
		{name: "bridge pending", saved: true, bridge: true, outcome: "saved_sync_pending"},
		{name: "both pending", saved: true, shared: true, bridge: true, outcome: "saved_sync_pending"},
		{name: "model failed and shared pending", failed: true, saved: true, shared: true, outcome: "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trace, logs := newObservedAIGenerationTrace(AISendCommand{}, do.AIConversation{}, "gpt-6.1-sol")
			trace.finish(tt.failed, tt.saved, tt.shared, tt.bridge)
			entry := logs.All()[1]
			assertAITraceFields(t, entry, map[string]any{
				"event": "finished", "outcome": tt.outcome,
				"generation_failed": tt.failed, "reply_saved": tt.saved,
				"shared_sync_pending": tt.shared, "bridge_sync_pending": tt.bridge,
			})
			wantLevel := zap.WarnLevel
			if tt.outcome == "completed" {
				wantLevel = zap.InfoLevel
			}
			if entry.Level != wantLevel {
				t.Errorf("finish level = %v, want %v", entry.Level, wantLevel)
			}
		})
	}
}

func TestAIGenerationTraceClampsNegativeDurations(t *testing.T) {
	trace, logs := newObservedAIGenerationTrace(AISendCommand{}, do.AIConversation{}, "gpt-6.1-sol")
	future := time.Now().Add(time.Hour)
	trace.started, trace.modelElapsed = future, -time.Second
	trace.failure("save", future, errors.New("private-save-error"))
	trace.finish(false, false, false, false)
	entries := logs.All()
	assertAITraceFields(t, entries[1], map[string]any{"elapsed_ms": int64(0), "stage_elapsed_ms": int64(0)})
	assertAITraceFields(t, entries[2], map[string]any{"elapsed_ms": int64(0), "model_elapsed_ms": int64(0)})
	if entries[1].Level != zap.ErrorLevel {
		t.Errorf("save failure level = %v, want error", entries[1].Level)
	}
}
