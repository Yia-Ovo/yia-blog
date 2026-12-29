package ioc

import (
	appSrv "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/config"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func registeredFixtureConfig(endpoint string, models ...config.AIRegisteredModelConfig) config.AIConfig {
	disabled := false
	return config.AIConfig{
		Enabled: true, BaseURL: endpoint, APIKey: "main-fixture-key", Model: "main-fixture-model",
		Gemini:    config.AIGeminiConfig{Enabled: true, Protocol: consts.AIProtocolGemini, BaseURL: endpoint, APIKey: "neon-fixture-key", Model: "neon-fixture-model"},
		CC:        config.AICCConfig{Enabled: true, BaseURL: endpoint, APIKey: "cc-fixture-key", Model: "cc-fixture-model"},
		WebSearch: config.AIWebSearchConfig{Enabled: &disabled}, Models: models,
	}
}

func deepseekFixtureModel(endpoint string) config.AIRegisteredModelConfig {
	return config.AIRegisteredModelConfig{Enabled: true, ID: "deepseek", Name: "DeepSeek", Protocol: "chat_completions", BaseURL: endpoint, Model: "deepseek-flash", APIKeyEnv: "YIA_IOC_DEEPSEEK_FIXTURE_API_KEY"}
}

func TestRegisteredDeepSeekKeepsExistingOptionsAndUsesItsStreamingAdapter(t *testing.T) {
	t.Setenv("YIA_IOC_DEEPSEEK_FIXTURE_API_KEY", "deepseek-fixture-key")
	var deepseekCalls, otherCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/chat/completions" {
			otherCalls.Add(1)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		deepseekCalls.Add(1)
		var payload struct {
			Model     string `json:"model"`
			Stream    bool   `json:"stream"`
			MaxTokens int    `json:"max_tokens"`
			Messages  []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if json.NewDecoder(request.Body).Decode(&payload) != nil || payload.Model != "deepseek-flash" || !payload.Stream || payload.MaxTokens != consts.AIChatMaxTokens || len(payload.Messages) < 2 {
			t.Error("registered DeepSeek request did not use its model and streaming contract")
		}
		if request.Header.Get("Authorization") != "Bearer deepseek-fixture-key" || request.Header.Get("x-api-key") != "" || request.Header.Get("x-goog-api-key") != "" {
			t.Error("registered DeepSeek request borrowed another provider credential")
		}
		if len(payload.Messages) >= 2 && (payload.Messages[0].Role != "system" || payload.Messages[len(payload.Messages)-1].Role != "user" || !strings.Contains(string(payload.Messages[len(payload.Messages)-1].Content), "独立模型测试")) {
			t.Error("registered DeepSeek request changed the conversation roles or original question")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"fixture private reasoning\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"DeepSeek完整回答\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	app := aiProviderTestApp(t, registeredFixtureConfig(server.URL+"/v1", deepseekFixtureModel(server.URL+"/v1")))
	overview, err := app.Overview(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(overview.Models) != 5 || overview.Model != "main-fixture-model" {
		t.Fatal("registered DeepSeek replaced an existing model option")
	}
	for _, id := range []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelGemini, consts.AIModelCC, "deepseek"} {
		option := aiProviderTestModelByID(t, overview.Models, id)
		if id == "deepseek" && (option.Name != "DeepSeek" || option.Model != "deepseek-flash") {
			t.Fatal("registered model identity was not exposed to the website")
		}
	}
	encoded, err := json.Marshal(overview)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "deepseek-fixture-key") || strings.Contains(string(encoded), server.URL) {
		t.Fatal("website model options exposed provider connection secrets")
	}
	cmd := appSrv.AISendCommand{AdminID: 1, ConversationID: "deepseek-registration-chat01", RequestID: "deepseek-registration-req01", ModelKey: "deepseek", ContextMode: consts.AIContextGeneral, Content: "独立模型测试"}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conversation, err := app.Conversation(context.Background(), 1, cmd.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		if len(conversation.Messages) == 2 && conversation.Messages[1].Status != consts.AIStatusPending {
			answer := conversation.Messages[1]
			if conversation.ModelKey != "deepseek" || answer.Status != consts.AIStatusCompleted || answer.ModelKey != "deepseek" || answer.Content != "DeepSeek完整回答" {
				t.Fatalf("registered DeepSeek did not complete the same conversation: %+v", conversation)
			}
			if deepseekCalls.Load() != 1 || otherCalls.Load() != 0 {
				t.Fatal("registered DeepSeek request repeated or silently used an existing provider")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("registered DeepSeek generation did not finish")
}

func TestInvalidRegisteredModelsAreSkippedWithoutChangingExistingProviders(t *testing.T) {
	t.Setenv("YIA_IOC_DEEPSEEK_FIXTURE_API_KEY", "deepseek-fixture-key")
	t.Setenv("YIA_IOC_REGISTERED_MISSING_API_KEY", "")
	valid := deepseekFixtureModel("https://example.invalid/v1")
	for _, sample := range []struct {
		name   string
		change func(*config.AIRegisteredModelConfig)
	}{
		{"disabled", func(model *config.AIRegisteredModelConfig) { model.Enabled = false }},
		{"missing_key", func(model *config.AIRegisteredModelConfig) { model.APIKeyEnv = "YIA_IOC_REGISTERED_MISSING_API_KEY" }},
		{"unsupported_protocol", func(model *config.AIRegisteredModelConfig) { model.Protocol = "unsupported" }},
		{"invalid_url", func(model *config.AIRegisteredModelConfig) { model.BaseURL = "not-a-url" }},
		{"url_credentials", func(model *config.AIRegisteredModelConfig) {
			model.BaseURL = "https://fixture:secret@example.invalid/v1"
		}},
		{"invalid_id", func(model *config.AIRegisteredModelConfig) { model.ID = "https://untrusted" }},
		{"reserved_id", func(model *config.AIRegisteredModelConfig) { model.ID = consts.AIModelDefault }},
		{"missing_model", func(model *config.AIRegisteredModelConfig) { model.Model = "" }},
		{"missing_name", func(model *config.AIRegisteredModelConfig) { model.Name = "" }},
	} {
		t.Run(sample.name, func(t *testing.T) {
			model := valid
			sample.change(&model)
			app := aiProviderTestApp(t, registeredFixtureConfig("https://example.invalid/v1", model))
			overview, err := app.Overview(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(overview.Models) != 4 || overview.Model != "main-fixture-model" {
				t.Fatal("invalid registered model enabled or disrupted an existing provider")
			}
			for _, id := range []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelGemini, consts.AIModelCC} {
				aiProviderTestModelByID(t, overview.Models, id)
			}
		})
	}
}

func TestDuplicateRegisteredModelDoesNotReplaceTheFirstBinding(t *testing.T) {
	t.Setenv("YIA_IOC_DEEPSEEK_FIXTURE_API_KEY", "deepseek-fixture-key")
	first := deepseekFixtureModel("https://example.invalid/v1")
	duplicate := first
	duplicate.Name, duplicate.Model = "Replacement", "replacement-model"
	app := aiProviderTestApp(t, registeredFixtureConfig("https://example.invalid/v1", first, duplicate))
	overview, err := app.Overview(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	option := aiProviderTestModelByID(t, overview.Models, "deepseek")
	if len(overview.Models) != 5 || option.Name != first.Name || option.Model != first.Model {
		t.Fatal("duplicate registered model replaced the first configured binding")
	}
}
