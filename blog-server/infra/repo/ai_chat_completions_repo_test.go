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
	"testing"
)

func TestAIChatCompletionsProtocolAndCompletion(t *testing.T) {
	for _, sample := range []struct {
		name, body string
		stream, ok bool
	}{
		{"json", `{"choices":[{"message":{"content":"答案"},"finish_reason":"stop"}]}`, false, true},
		{"thinking_only", `{"choices":[{"message":{"reasoning_content":"秘密思考"},"finish_reason":"stop"}]}`, false, false},
		{"truncated_json", `{"choices":[{"message":{"content":"半段答案"},"finish_reason":"length"}]}`, false, false},
		{"stream", "data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"秘密思考\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"答案\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", true, true},
		{"interrupted", "data: {\"choices\":[{\"delta\":{\"content\":\"半段答案\"}}]}\n\n", true, false},
		{"truncated_stream", "data: {\"choices\":[{\"delta\":{\"content\":\"半段答案\"},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n", true, false},
		{"provider_error", "data: {\"error\":{\"message\":\"test-key secret\"}}\n\n", true, false},
		{"tool_call", `{"choices":[{"message":{"content":""},"finish_reason":"tool_calls"}]}`, false, false},
		{"too_long", fmt.Sprintf(`{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, strings.Repeat("长", consts.AIAnswerMaxRunes+1)), false, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("incorrect endpoint or auth")
				}
				var payload struct {
					Model     string `json:"model"`
					MaxTokens int    `json:"max_tokens"`
					Stream    bool   `json:"stream"`
					Messages  []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Model != "gemini-test" || payload.MaxTokens != consts.AIChatMaxTokens || !payload.Stream || len(payload.Messages) != 3 {
					t.Error("incorrect request contract")
				}
				if payload.Messages[0].Role != "system" || !strings.Contains(string(payload.Messages[1].Content), "参考数据") || !strings.Contains(string(payload.Messages[1].Content), "data:image/png;base64,AQID") || strings.Contains(string(payload.Messages[2].Content), "assistant-file") {
					t.Error("attachment or instruction roles corrupted")
				}
				if sample.stream {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = w.Write([]byte(sample.body))
			}))
			defer server.Close()
			answer, err := NewAIChatCompletionsRepo(server.URL+"/v1", "test-key", "gemini-test").Reply(context.Background(), "系统说明", []do.AIModelMessage{{Role: "user", Content: "提问", Attachments: []do.AIAttachment{{Name: "代码", MediaType: "text/plain", Data: "context"}, {Name: "图", MediaType: "image/png", Data: "AQID"}}}, {Role: "assistant", Content: "旧答复", Attachments: []do.AIAttachment{{Name: "assistant-file", MediaType: "text/plain", Data: "hidden"}}}})
			if sample.ok && (err != nil || answer != "答案") {
				t.Fatalf("valid reply failed: %s %v", answer, err)
			}
			if !sample.ok && (err == nil || strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "秘密")) {
				t.Fatalf("incomplete or sensitive reply accepted: %v", err)
			}
		})
	}
}

func TestAIChatRejectsRedirectAndCancellation(t *testing.T) {
	visits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visits++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(302)
		_, _ = w.Write([]byte("test-key secret"))
	}))
	defer server.Close()
	provider := NewAIChatCompletionsRepo(server.URL, "test-key", "model")
	_, err := provider.Reply(context.Background(), "", nil)
	if err == nil || visits != 0 || strings.Contains(err.Error(), "test-key") {
		t.Fatal("redirect or secret exposure")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Reply(ctx, "", nil); err == nil {
		t.Fatal("canceled request accepted")
	}
}
