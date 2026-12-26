package ioc

import (
	"blog-server/api/dto"
	appSrv "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/config"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	domainSrv "blog-server/domain/service"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestGeminiOnlyBecomesDefaultProvider(t *testing.T) {
	for _, sample := range []struct {
		name, protocol, path, query, response string
	}{
		{"native", consts.AIProtocolGemini, "/v1beta/models/gemini-test:streamGenerateContent", "alt=sse", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"Gemini reply"}]}}]}`},
		{"chat_completions", consts.AIProtocolChatCompletions, "/v1/chat/completions", "", `{"choices":[{"finish_reason":"stop","message":{"content":"Gemini reply"}}]}`},
	} {
		t.Run(sample.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != sample.path || r.URL.RawQuery != sample.query {
					t.Errorf("unexpected protocol request: %s %s", r.Method, r.URL.String())
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if sample.protocol == consts.AIProtocolGemini {
					if r.Header.Get("x-goog-api-key") != "gemini-test-key" || r.Header.Get("Authorization") != "" || body["systemInstruction"] == nil || body["contents"] == nil {
						t.Error("default Gemini request did not use native credentials and body")
					}
				} else {
					var requestedModel string
					if json.Unmarshal(body["model"], &requestedModel) != nil || requestedModel != "gemini-test" || r.Header.Get("Authorization") != "Bearer gemini-test-key" || r.Header.Get("x-goog-api-key") != "" {
						t.Error("default Gemini request did not use chat completions credentials and model")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(sample.response))
			}))
			defer server.Close()
			cfg := config.AIConfig{Enabled: true, Model: "responses-test", Gemini: config.AIGeminiConfig{Enabled: true, Protocol: sample.protocol, BaseURL: server.URL + "/v1", APIKey: "gemini-test-key", Model: "gemini-test"}}
			providers := newAIProviders(cfg)
			if providers.defaultProvider == nil || providers.defaultModel != "gemini-test" || providers.geminiProvider != nil {
				t.Fatal("Gemini-only configuration did not become the sole default provider")
			}
			answer, err := providers.defaultProvider.Reply(context.Background(), "system", []do.AIModelMessage{{Role: "user", Content: "hello"}})
			if err != nil || answer != "Gemini reply" {
				t.Fatalf("default provider reply failed: %q %v", answer, err)
			}
			overview, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if overview.Model != "gemini-test" || len(overview.Models) != 1 || overview.Models[0].ID != consts.AIModelDefault || overview.Models[0].Model != "gemini-test" {
				t.Fatalf("website model options did not match Gemini-only configuration: %+v", overview.Models)
			}
		})
	}
}

func TestResponsesDefaultRemainsWithOptionalGemini(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/responses":
			var body struct {
				Model  string `json:"model"`
				Stream bool   `json:"stream"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "responses-test" || !body.Stream || r.Header.Get("Authorization") != "Bearer responses-test-key" || r.Header.Get("x-goog-api-key") != "" {
				t.Error("configured Responses default changed its model or protocol")
			}
			_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Responses reply"}]}]}`))
		case "/v1beta/models/gemini-test:streamGenerateContent":
			if r.Header.Get("x-goog-api-key") != "gemini-test-key" || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "alt=sse" {
				t.Error("optional Gemini did not retain its independent credentials")
			}
			_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"Gemini reply"}]}}]}`))
		default:
			t.Errorf("unexpected provider path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg := config.AIConfig{Enabled: true, BaseURL: server.URL + "/v1", APIKey: "responses-test-key", Model: "responses-test", Gemini: config.AIGeminiConfig{Enabled: true, Protocol: consts.AIProtocolGemini, BaseURL: server.URL + "/v1", APIKey: "gemini-test-key", Model: "gemini-test"}}
	providers := newAIProviders(cfg)
	if providers.defaultProvider == nil || providers.geminiProvider == nil {
		t.Fatal("configured providers were not both assembled")
	}
	if sol := newAISolProvider(cfg); sol == nil || sol == providers.defaultProvider || sol == providers.geminiProvider {
		t.Fatal("main Responses configuration did not assemble an independent Sol provider")
	}
	for _, sample := range []struct {
		provider domainRepo.AIModelRepo
		answer   string
	}{{providers.defaultProvider, "Responses reply"}, {providers.geminiProvider, "Gemini reply"}} {
		answer, err := sample.provider.Reply(context.Background(), "system", []do.AIModelMessage{{Role: "user", Content: "hello"}})
		if err != nil || answer != sample.answer {
			t.Fatalf("provider reply failed: %q %v", answer, err)
		}
	}
	overview, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defaultModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelDefault)
	geminiModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelGemini)
	solModel := aiProviderTestModelByID(t, overview.Models, consts.AIModelSol)
	if overview.Model != "responses-test" || len(overview.Models) != 3 || defaultModel.Model != "responses-test" || geminiModel.Model != "gemini-test" || geminiModel.Name != "Neon" || solModel.Name != "Sol" || solModel.Model != appSrv.AISolModelName {
		t.Fatalf("configured Responses default or optional Gemini changed: %+v", overview.Models)
	}
}

// aiProviderTestModelByID 校验唯一模型身份，不将通道能力绑定到列表位置。
func aiProviderTestModelByID(t *testing.T, options []dto.AIModelOption, id string) dto.AIModelOption {
	t.Helper()
	var result dto.AIModelOption
	count := 0
	for _, option := range options {
		if option.ID == id {
			result = option
			count++
		}
	}
	if count != 1 {
		t.Fatalf("model %q appeared %d times: %+v", id, count, options)
	}
	return result
}

func TestUnconfiguredOrInvalidGeminiDoesNotEnableAssistant(t *testing.T) {
	for _, sample := range []struct {
		name   string
		gemini config.AIGeminiConfig
	}{
		{"unconfigured", config.AIGeminiConfig{}},
		{"disabled", config.AIGeminiConfig{APIKey: "test-key", Protocol: consts.AIProtocolGemini}},
		{"missing_key", config.AIGeminiConfig{Enabled: true, Protocol: consts.AIProtocolGemini}},
		{"invalid_protocol", config.AIGeminiConfig{Enabled: true, APIKey: "test-key", Protocol: "unsupported"}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			cfg := config.AIConfig{Enabled: true, Gemini: sample.gemini}
			if providers := newAIProviders(cfg); providers.defaultProvider != nil || providers.geminiProvider != nil {
				t.Fatal("unconfigured or invalid Gemini assembled a provider")
			}
			if _, err := aiProviderTestApp(t, cfg).Overview(context.Background(), 1); err == nil {
				t.Fatal("unconfigured or invalid Gemini enabled the assistant")
			}
		})
	}
}

// aiProviderTestApp 通过实际IOC检查模型列表；管理员与数据仅存在测试环境中。
func aiProviderTestApp(t *testing.T, cfg config.AIConfig) *appSrv.AIAppService {
	t.Helper()
	t.Setenv(consts.AIKeyEnv, "")
	t.Setenv(consts.AIGeminiKeyEnv, "")
	t.Setenv(consts.AICCKeyEnv, "")
	cfg.DataDir = filepath.Join(t.TempDir(), "state")
	cfg.KnowledgeDir = filepath.Join(t.TempDir(), "knowledge")
	cfg.AllowedAdminIDs = []uint64{1}
	container := NewContainer(nil, nil, &config.GlobalConfig{AI: cfg})
	// AI领域服务持有同一管理员领域服务指针，用测试仓储替换其数据库依赖。
	*container.AdminDomain = *domainSrv.NewAdminDomainService(aiProviderTestAdmins{})
	container.AdminDomain.ConfigureAuthorization(domainSrv.NewAdminAuthorizationDomainService(aiProviderTestAdmins{}, nil))
	return container.AIApp
}

type aiProviderTestAdmins struct{ domainRepo.AdminMysqlRepo }

func (aiProviderTestAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	return &model.AdminModel{ID: id, Role: consts.AdminRoleNormal, Status: consts.AdminStatusEnabled}, nil
}
