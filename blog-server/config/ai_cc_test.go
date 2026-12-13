package config

import (
	"blog-server/common/consts"
	"encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestCCConfigExplicitEnableAndIndependentCredentials(t *testing.T) {
	t.Setenv(consts.AIKeyEnv, "default-test-key")
	t.Setenv(consts.AIGeminiKeyEnv, "neon-test-key")
	t.Setenv(consts.AICCKeyEnv, " cc-test-key ")
	effective := (AIConfig{}).Effective()
	if effective.CC.Enabled || effective.CC.Model != "gemini-4-neon-cc-format" || effective.CC.APIKey != "cc-test-key" || effective.APIKey != "default-test-key" || effective.Gemini.APIKey != "neon-test-key" {
		t.Fatal("CC defaults changed enabled state or crossed independent credentials")
	}
	data, err := json.Marshal(effective)
	if err != nil || strings.Contains(string(data), "test-key") {
		t.Fatal("AI configuration exposed a provider credential")
	}
	var parsed AIConfig
	if err := yaml.Unmarshal([]byte("cc:\n  enabled: true\n  base_url: https://cc.example.invalid/v1\n  model: configured-cc\n"), &parsed); err != nil {
		t.Fatal(err)
	}
	parsed = parsed.Effective()
	if !parsed.CC.Enabled || parsed.CC.BaseURL != "https://cc.example.invalid/v1" || parsed.CC.Model != "configured-cc" || parsed.CC.APIKey != "cc-test-key" {
		t.Fatal("explicit CC configuration or environment override was lost")
	}
}

func TestCCConfigOnlyReusesCredentialsAtSameAddress(t *testing.T) {
	t.Setenv(consts.AIKeyEnv, "default-test-key")
	t.Setenv(consts.AIGeminiKeyEnv, "neon-test-key")
	t.Setenv(consts.AICCKeyEnv, "")
	for _, sample := range []struct {
		name   string
		config AIConfig
		key    string
	}{
		{"same_default_prefers_default", AIConfig{}, "default-test-key"},
		{"same_default_trailing_slash", AIConfig{CC: AICCConfig{BaseURL: "https://anyrouter.top/v1/"}}, "default-test-key"},
		{"independent_cc_key", AIConfig{CC: AICCConfig{APIKey: "configured-cc-key"}}, "configured-cc-key"},
		{"same_neon_only", AIConfig{Gemini: AIGeminiConfig{BaseURL: "https://neon.example.invalid/v1"}, CC: AICCConfig{BaseURL: "https://neon.example.invalid/v1"}}, "neon-test-key"},
		{"different_address", AIConfig{CC: AICCConfig{BaseURL: "https://cc.example.invalid/v1"}}, ""},
		{"different_version_is_not_same_address", AIConfig{CC: AICCConfig{BaseURL: "https://anyrouter.top/v1beta"}}, ""},
	} {
		t.Run(sample.name, func(t *testing.T) {
			effective := sample.config.Effective()
			if effective.CC.APIKey != sample.key || effective.CC.Enabled {
				t.Fatal("CC credential reuse crossed address or enabled the channel")
			}
		})
	}
	t.Setenv(consts.AIKeyEnv, "")
	if effective := (AIConfig{}).Effective(); effective.CC.APIKey != "neon-test-key" {
		t.Fatal("same-address Neon credential could not serve explicitly configured CC")
	}
}
