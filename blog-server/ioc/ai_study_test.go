package ioc

import (
	"blog-server/config"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSolUsesIndependentMainResponsesCredentialsAndFixedModel(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer main-key" {
			t.Errorf("wrong Sol protocol or credential: %s", r.URL.Path)
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "gpt-6.1-sol" {
			t.Errorf("Sol used configured default or other channel model: %q", body.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"sol answer"}]}]}`))
	}))
	defer server.Close()
	cfg := config.AIConfig{BaseURL: server.URL + "/v1", APIKey: "main-key", Model: "unrelated-default", Gemini: config.AIGeminiConfig{Enabled: true, APIKey: "neon-key", Model: "neon-model"}, CC: config.AICCConfig{Enabled: true, APIKey: "cc-key", Model: "cc-model"}}
	provider := newAISolProvider(cfg)
	if provider == nil {
		t.Fatal("main channel did not configure Sol")
	}
	answer, err := provider.Reply(context.Background(), "system", []do.AIModelMessage{{Role: "user", Content: "hello"}})
	if err != nil || answer != "sol answer" || calls != 1 {
		t.Fatalf("Sol response: %q %v calls=%d", answer, err, calls)
	}
	cfg.APIKey = ""
	if newAISolProvider(cfg) != nil {
		t.Fatal("borrowed Gemini/CC credential as Sol")
	}
	cfg.APIKey = "main-key"
	cfg.BaseURL = ""
	if newAISolProvider(cfg) != nil {
		t.Fatal("missing main Responses endpoint accepted")
	}
}
