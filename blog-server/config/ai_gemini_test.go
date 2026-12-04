package config

import (
	"blog-server/common/consts"
	"testing"
)

func TestGeminiConfigExplicitEnableAndKeyIsolation(t *testing.T) {
	t.Setenv(consts.AIKeyEnv, "default-test-key")
	t.Setenv(consts.AIGeminiKeyEnv, "gemini-test-key")
	effective := (AIConfig{}).Effective()
	if effective.Gemini.Enabled || effective.APIKey != "default-test-key" || effective.Gemini.APIKey != "gemini-test-key" || effective.Gemini.Model != "gemini-4-neon" {
		t.Fatal("Gemini enabled implicitly or keys crossed")
	}
	t.Setenv(consts.AIGeminiKeyEnv, "")
	effective = (AIConfig{Gemini: AIGeminiConfig{Enabled: true, BaseURL: "https://example.invalid/v1", Model: "configured-model"}}).Effective()
	if !effective.Gemini.Enabled || effective.Gemini.APIKey != "" || effective.Gemini.BaseURL != "https://example.invalid/v1" || effective.Gemini.Model != "configured-model" {
		t.Fatal("explicit config changed or default key crossed provider boundary")
	}
	effective = (AIConfig{Gemini: AIGeminiConfig{Enabled: true}}).Effective()
	if effective.Gemini.APIKey != "default-test-key" {
		t.Fatal("same endpoint could not reuse the configured key")
	}
}
