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

func TestGeminiNativeContractAndCompletion(t *testing.T) {
	for _, sample := range []struct {
		name, body string
		status     int
		ok         bool
	}{
		{"complete", `{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"隐藏思考","thought":true},{"text":"最终"},{"text":"答复"}]}}]}`, 200, true},
		{"thinking_only", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"隐藏思考","thought":true}]}}]}`, 200, false},
		{"truncated", `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":"半段正文"}]}}]}`, 200, false},
		{"blocked", `{"promptFeedback":{"blockReason":"SAFETY"}}`, 200, false},
		{"empty_candidates", `{"candidates":[]}`, 200, false},
		{"malformed", `{"candidates":`, 200, false},
		{"error", `{"error":{"message":"test-key private-context"}}`, 200, false},
		{"http_error", `{"error":{"message":"test-key private-context"}}`, 503, false},
		{"too_long", fmt.Sprintf(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, strings.Repeat("长", consts.AIAnswerMaxRunes+1)), 200, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1beta/models/gemini-test:generateContent" || r.Header.Get("x-goog-api-key") != "test-key" || r.URL.RawQuery != "" {
					t.Error("invalid native endpoint or credential placement")
				}
				var request struct {
					SystemInstruction aiGeminiContent   `json:"systemInstruction"`
					Contents          []aiGeminiContent `json:"contents"`
					GenerationConfig  struct {
						MaxOutputTokens int `json:"maxOutputTokens"`
					} `json:"generationConfig"`
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || request.GenerationConfig.MaxOutputTokens != consts.AIChatMaxTokens || len(request.Contents) != 3 || len(request.SystemInstruction.Parts) != 1 || request.SystemInstruction.Parts[0].Text != "系统说明" {
					t.Error("invalid native input")
				}
				if request.Contents[0].Role != "user" || request.Contents[1].Role != "model" || request.Contents[2].Role != "user" {
					t.Error("roles not converted")
				}
				parts := request.Contents[0].Parts
				if len(parts) != 5 || parts[0].Text != "检索资料" || parts[1].Text != "项目问题" || !strings.Contains(parts[2].Text, "参考数据") || parts[4].InlineData == nil || parts[4].InlineData.MIMEType != "image/png" || parts[4].InlineData.Data != "AQID" {
					t.Error("content order or attachments not preserved")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(sample.status)
				_, _ = w.Write([]byte(sample.body))
			}))
			defer server.Close()
			provider := NewAIGeminiRepo(server.URL+"/v1", "test-key", "gemini-test")
			answer, err := provider.Reply(context.Background(), "系统说明", []do.AIModelMessage{{Role: "user", Content: "检索资料"}, {Role: "user", Content: "项目问题", Attachments: []do.AIAttachment{{Name: "代码", MediaType: "text/plain", Data: "example"}, {Name: "图片", MediaType: "image/png", Data: "AQID"}}}, {Role: "assistant", Content: "历史答复"}, {Role: "user", Content: "追问"}})
			if sample.ok && (err != nil || answer != "最终答复") {
				t.Fatalf("complete answer rejected: %s %v", answer, err)
			}
			if !sample.ok && (err == nil || strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "private-context") || answer != "") {
				t.Fatalf("incomplete or sensitive output accepted: %v", err)
			}
		})
	}
}

func TestGeminiRejectsRedirectAndCanceledRequest(t *testing.T) {
	visits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visits++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(302)
	}))
	defer server.Close()
	provider := NewAIGeminiRepo(server.URL+"/v1beta", "test-key", "model")
	if _, err := provider.Reply(context.Background(), "说明", nil); err == nil || visits != 0 {
		t.Fatal("redirect followed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Reply(ctx, "说明", nil); err == nil {
		t.Fatal("canceled request was sent")
	}
}
