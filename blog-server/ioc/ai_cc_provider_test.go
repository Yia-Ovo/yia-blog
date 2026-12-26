package ioc

import (
	appSrv "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/config"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCCOnlyBecomesNamedDefaultWithoutDuplicateOption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "cc-test-key" || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Error("CC default did not use its standard Messages protocol")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"CC reply"}]}`))
	}))
	defer server.Close()
	cfg := config.AIConfig{Enabled: true, Model: "default-test", CC: config.AICCConfig{Enabled: true, BaseURL: server.URL + "/v1", APIKey: "cc-test-key", Model: "cc-test"}}
	providers := newAIProviders(cfg)
	if providers.defaultProvider == nil || providers.defaultModel != "cc-test" || providers.defaultName != "CC" || providers.ccProvider != nil || providers.geminiProvider != nil {
		t.Fatal("CC-only configuration was not the sole named default")
	}
	answer, err := providers.defaultProvider.Reply(context.Background(), "system", []do.AIModelMessage{{Role: "user", Content: "hello"}})
	if err != nil || answer != "CC reply" {
		t.Fatalf("CC default failed: %q %v", answer, err)
	}
	overview, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1)
	if err != nil || len(overview.Models) != 1 || overview.Models[0].ID != consts.AIModelDefault || overview.Models[0].Name != "CC" || overview.Models[0].Model != "cc-test" {
		t.Fatalf("CC-only website options did not match the configured provider: %+v %v", overview, err)
	}
}

func TestCCAndNeonRemainIndependentWithResponsesDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/responses":
			if r.Header.Get("Authorization") != "Bearer default-test-key" || r.Header.Get("x-api-key") != "" || r.Header.Get("x-goog-api-key") != "" {
				t.Error("Responses credential was changed by CC")
			}
			_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"default reply"}]}]}`))
		case "/v1/messages":
			var requestedModel string
			if r.Header.Get("x-api-key") != "cc-test-key" || r.Header.Get("Authorization") != "" || r.Header.Get("x-goog-api-key") != "" || json.Unmarshal(body["model"], &requestedModel) != nil || requestedModel != "cc-test" {
				t.Error("CC crossed protocol, model or credential")
			}
			_, _ = w.Write([]byte(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"CC reply"}]}`))
		case "/v1beta/models/neon-test:streamGenerateContent":
			if r.Header.Get("x-goog-api-key") != "neon-test-key" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" || r.URL.RawQuery != "alt=sse" {
				t.Error("Neon crossed protocol or credential")
			}
			_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"Neon reply"}]}}]}`))
		default:
			t.Error("unexpected provider path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg := config.AIConfig{Enabled: true, BaseURL: server.URL + "/v1", APIKey: "default-test-key", Model: "default-test", Gemini: config.AIGeminiConfig{Enabled: true, Protocol: consts.AIProtocolGemini, BaseURL: server.URL + "/v1", APIKey: "neon-test-key", Model: "neon-test"}, CC: config.AICCConfig{Enabled: true, BaseURL: server.URL + "/v1", APIKey: "cc-test-key", Model: "cc-test"}}
	providers := newAIProviders(cfg)
	if providers.defaultProvider == nil || providers.ccProvider == nil || providers.geminiProvider == nil {
		t.Fatal("three configured providers were not independently assembled")
	}
	if sol := newAISolProvider(cfg); sol == nil || sol == providers.defaultProvider || sol == providers.ccProvider || sol == providers.geminiProvider {
		t.Fatal("main Responses configuration did not assemble an independent Sol provider")
	}
	for _, sample := range []struct {
		provider domainRepo.AIModelRepo
		answer   string
	}{{providers.defaultProvider, "default reply"}, {providers.ccProvider, "CC reply"}, {providers.geminiProvider, "Neon reply"}} {
		answer, err := sample.provider.Reply(context.Background(), "system", []do.AIModelMessage{{Role: "user", Content: "hello"}})
		if err != nil || answer != sample.answer {
			t.Fatalf("independent provider returned another channel: %q %v", answer, err)
		}
	}
	overview, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defaultModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelDefault)
	ccModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelCC)
	neonModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelGemini)
	solModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelSol)
	if len(overview.Models) != 4 || defaultModel.Model != "default-test" || ccModel.Name != "CC" || ccModel.Model != "cc-test" || neonModel.Name != "Neon" || neonModel.Model != "neon-test" || solModel.Name != "Sol" || solModel.Model != appSrv.AISolModelName {
		t.Fatalf("website did not distinguish independent default/Sol/CC/Neon models: %+v", overview.Models)
	}
}

func TestCCDoesNotReplaceNeonOnlyDefault(t *testing.T) {
	cfg := config.AIConfig{Enabled: true, Gemini: config.AIGeminiConfig{Enabled: true, Protocol: consts.AIProtocolGemini, BaseURL: "https://example.invalid/v1", APIKey: "neon-key", Model: "neon-test"}, CC: config.AICCConfig{Enabled: true, BaseURL: "https://example.invalid/v1", APIKey: "cc-key", Model: "cc-test"}}
	providers := newAIProviders(cfg)
	if providers.defaultProvider == nil || providers.defaultModel != "neon-test" || providers.defaultName != "Neon" || providers.geminiProvider != nil || providers.ccProvider == nil {
		t.Fatal("CC changed the existing Neon-only default")
	}
	overview, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1)
	if err != nil || len(overview.Models) != 2 || overview.Models[0].Name != "Neon" || overview.Models[1].ID != consts.AIModelCC || overview.Models[1].Name != "CC" {
		t.Fatal("Neon default and CC were duplicated or confused")
	}
}

func TestUnconfiguredCCDoesNotEnableAssistant(t *testing.T) {
	for _, cc := range []config.AICCConfig{{}, {APIKey: "cc-key"}, {Enabled: true}} {
		cfg := config.AIConfig{Enabled: true, CC: cc}
		if providers := newAIProviders(cfg); providers.defaultProvider != nil || providers.ccProvider != nil || providers.geminiProvider != nil {
			t.Fatal("disabled or missing-key CC assembled a provider")
		}
		if _, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1); err == nil {
			t.Fatal("disabled or missing-key CC enabled the assistant")
		}
	}
}
