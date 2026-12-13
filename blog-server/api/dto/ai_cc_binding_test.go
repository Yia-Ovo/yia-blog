package dto

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

func TestAISendJSONBindingAcceptsCCAndRejectsUnknownModel(t *testing.T) {
	for _, key := range []string{"cc", "gemini", "default", "unconfigured"} {
		t.Run(key, func(t *testing.T) {
			body := `{"conversation_id":"cc-json-conversation","request_id":"cc-json-request-001","content":"hello","context_mode":"general","model_key":"` + key + `"}`
			request := httptest.NewRequest("POST", "/send", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			var command AISendReq
			err := binding.JSON.Bind(request, &command)
			if key == "unconfigured" {
				if err == nil {
					t.Fatal("unknown model passed HTTP binding")
				}
				return
			}
			if err != nil || command.ModelKey != key || command.ConversationID != "cc-json-conversation" {
				t.Fatalf("model did not pass unchanged to the application: %v", err)
			}
		})
	}
}
