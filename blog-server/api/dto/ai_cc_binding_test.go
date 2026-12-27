package dto

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

func TestAISendJSONBindingAcceptsRegisteredKeysAndRejectsOversizedModel(t *testing.T) {
	// 配置归属由 Domain 核验；HTTP 只限制字段容量，允许未来注册键透传。
	for _, key := range []string{"cc", "gemini", "default", "future-model", strings.Repeat("x", 65)} {
		t.Run(key, func(t *testing.T) {
			body := `{"conversation_id":"cc-json-conversation","request_id":"cc-json-request-001","content":"hello","context_mode":"general","model_key":"` + key + `"}`
			request := httptest.NewRequest("POST", "/send", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			var command AISendReq
			err := binding.JSON.Bind(request, &command)
			if len(key) > 64 {
				if err == nil {
					t.Fatal("oversized model passed HTTP binding")
				}
				return
			}
			if err != nil || command.ModelKey != key || command.ConversationID != "cc-json-conversation" {
				t.Fatalf("model did not pass unchanged to the application: %v", err)
			}
		})
	}
}
