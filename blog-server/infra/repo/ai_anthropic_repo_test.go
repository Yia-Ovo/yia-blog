package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnthropicMessagesContractAndCompletion(t *testing.T) {
	for _, sample := range []struct {
		name, body string
		status     int
		ok         bool
	}{
		{"complete", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","text":"隐藏思考","thinking":"私有思考","signature":"签名"},{"type":"redacted_thinking","data":"私有数据"},{"type":"text","text":"最终"},{"type":"text","text":"答复"}]}`, 200, true},
		{"thinking_only", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","text":"不是正文"}]}`, 200, false},
		{"empty_content", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[]}`, 200, false},
		{"truncated", `{"type":"message","role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"半段答复"}]}`, 200, false},
		{"tool_turn", `{"type":"message","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"read_file"}]}`, 200, false},
		{"tool_block", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"答复"},{"type":"tool_use","name":"read_file"}]}`, 200, false},
		{"wrong_role", `{"type":"message","role":"user","stop_reason":"end_turn","content":[{"type":"text","text":"答复"}]}`, 200, false},
		{"wrong_type", `{"type":"error","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"答复"}]}`, 200, false},
		{"missing_block_type", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"text":"答复"}]}`, 200, false},
		{"malformed", `{"type":"message",`, 200, false},
		{"provider_error", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"不能接受"}],"error":{"message":"test-key private-context"}}`, 200, false},
		{"http_error", `{"error":{"message":"test-key private-context"}}`, 403, false},
		{"too_long", fmt.Sprintf(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":%q}]}`, strings.Repeat("长", consts.AIAnswerMaxRunes+1)), 200, false},
		{"too_large_body", strings.Repeat(" ", (4<<20)+1), 200, false},
		{"invalid_utf8", "{\"type\":\"message\",\"role\":\"assistant\",\"stop_reason\":\"end_turn\",\"content\":[{\"type\":\"text\",\"text\":\"\xff\"}]}", 200, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" || r.URL.RawQuery != "" || r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") || r.Header.Get("Content-Type") != "application/json" {
					t.Error("invalid Messages endpoint or credential placement")
				}
				var request struct {
					Model     string               `json:"model"`
					System    string               `json:"system"`
					Messages  []aiAnthropicMessage `json:"messages"`
					MaxTokens int                  `json:"max_tokens"`
					Stream    bool                 `json:"stream"`
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != "gemini-cc-test" || request.System != "系统说明" || request.MaxTokens != consts.AIChatMaxTokens || !request.Stream || len(request.Messages) != 3 {
					t.Error("invalid Messages input")
				} else {
					if request.Messages[0].Role != "user" || request.Messages[1].Role != "assistant" || request.Messages[2].Role != "user" {
						t.Error("history roles not preserved")
					}
					parts := request.Messages[0].Content
					if len(parts) != 5 || parts[0].Text != "检索资料" || parts[1].Text != "项目问题" || !strings.Contains(parts[2].Text, "参考数据") || !strings.Contains(parts[2].Text, "代码\nexample") || parts[3].Text != "用户图片附件：图片" || parts[4].Type != "image" || parts[4].Source == nil || parts[4].Source.Type != "base64" || parts[4].Source.MediaType != "image/png" || parts[4].Source.Data != "AQID" {
						t.Error("reference text or image attachment not preserved")
					}
					if len(request.Messages[1].Content) != 1 || request.Messages[1].Content[0].Text != "历史答复" {
						t.Error("assistant attachment entered provider history")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(sample.status)
				_, _ = w.Write([]byte(sample.body))
			}))
			defer server.Close()
			provider := NewAIAnthropicRepo(server.URL+"/v1", "test-key", "gemini-cc-test")
			answer, err := provider.Reply(context.Background(), "系统说明", []do.AIModelMessage{
				{Role: "user", Content: "检索资料"},
				{Role: "user", Content: "项目问题", Attachments: []do.AIAttachment{{Name: "代码", MediaType: "text/plain", Data: "example"}, {Name: "图片", MediaType: "image/png", Data: "AQID"}}},
				{Role: "assistant", Content: "历史答复", Attachments: []do.AIAttachment{{Name: "assistant-file", MediaType: "text/plain", Data: "不可发送"}}},
				{Role: "user", Content: "追问"},
			})
			if sample.ok && (err != nil || answer != "最终答复") {
				t.Fatalf("completed reply rejected: %q %v", answer, err)
			}
			if !sample.ok && (err == nil || answer != "" || strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "private-context")) {
				t.Fatalf("incomplete or sensitive output accepted: %v", err)
			}
		})
	}
}

func TestAnthropicEndpointNormalizationAndInvalidRole(t *testing.T) {
	var visits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visits.Add(1)
		if r.URL.Path != "/v1/messages" {
			t.Error("API version duplicated")
		}
		_, _ = w.Write([]byte(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"OK"}]}`))
	}))
	defer server.Close()
	for _, suffix := range []string{"", "/", "/v1", "/v1/"} {
		if answer, err := NewAIAnthropicRepo(server.URL+suffix, "test-key", "model").Reply(context.Background(), "说明", []do.AIModelMessage{{Role: "user", Content: "问题"}}); err != nil || answer != "OK" {
			t.Fatalf("base %q rejected: %q %v", suffix, answer, err)
		}
	}
	before := visits.Load()
	if _, err := NewAIAnthropicRepo(server.URL, "test-key", "model").Reply(context.Background(), "说明", []do.AIModelMessage{{Role: "system", Content: "不是用户消息"}}); err == nil || visits.Load() != before {
		t.Fatal("unsupported history role reached provider")
	}
	if _, err := NewAIAnthropicRepo("://test-key", "test-key", "model").Reply(context.Background(), "说明", nil); err == nil || strings.Contains(err.Error(), "test-key") {
		t.Fatal("invalid endpoint leaked credentials")
	}
}

func TestAnthropicRejectsRedirectAndCanceledRequest(t *testing.T) {
	var targetVisits, sourceVisits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetVisits.Add(1) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceVisits.Add(1)
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	provider := NewAIAnthropicRepo(server.URL+"/v1", "test-key", "model")
	if _, err := provider.Reply(context.Background(), "说明", nil); err == nil || targetVisits.Load() != 0 {
		t.Fatal("credential-bearing redirect followed")
	}
	before := sourceVisits.Load()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Reply(ctx, "说明", nil); err == nil || sourceVisits.Load() != before {
		t.Fatal("canceled request reached provider")
	}
}

func TestAnthropicInFlightCancellation(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := NewAIAnthropicRepo(server.URL, "test-key", "model").Reply(ctx, "说明", nil)
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("provider request did not begin")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || strings.Contains(err.Error(), "test-key") {
			t.Fatal("in-flight cancellation not returned safely")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("provider call remained blocked after cancellation")
	}
}

func TestAnthropicSSEStreamingDeltasAndThinkingFilter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		flusher, _ := w.(http.Flusher)
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"type":"message","role":"assistant"}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"隐藏推理"}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"流式"}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"正文"}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":1}`,
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
		}
		for _, frame := range events {
			_, _ = fmt.Fprintf(w, "%s\n\n", frame)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer server.Close()

	provider := NewAIAnthropicRepo(server.URL+"/v1", "test-key", "cc-stream")
	var deltas []string
	answer, err := provider.ReplyStream(context.Background(), "系统说明", []do.AIModelMessage{{Role: "user", Content: "你好"}}, func(delta string) {
		deltas = append(deltas, delta)
	})
	if err != nil || answer != "流式正文" || strings.Join(deltas, "|") != "流式|正文" {
		t.Fatalf("unexpected Anthropic SSE result: answer=%q deltas=%v err=%v", answer, deltas, err)
	}
}
