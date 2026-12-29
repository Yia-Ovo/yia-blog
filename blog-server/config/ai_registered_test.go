package config

import (
	"blog-server/common/consts"
	"encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestRegisteredModelConfigUsesIndependentEnvironmentCredentials(t *testing.T) {
	t.Setenv(consts.AIKeyEnv, "main-fixture-key")
	t.Setenv("YIA_DEEPSEEK_FIXTURE_API_KEY", "  deepseek-fixture-key  ")
	t.Setenv("YIA_MISSING_FIXTURE_API_KEY", "")
	input := AIConfig{Models: []AIRegisteredModelConfig{
		{Enabled: true, ID: "deepseek", Name: "DeepSeek", Protocol: "chat_completions", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-flash", APIKeyEnv: "YIA_DEEPSEEK_FIXTURE_API_KEY"},
		{Enabled: true, ID: "missing", Name: "Missing", Protocol: "chat_completions", BaseURL: "https://example.invalid/v1", Model: "fixture-model", APIKeyEnv: "YIA_MISSING_FIXTURE_API_KEY"},
		{Enabled: false, ID: "disabled", APIKeyEnv: "YIA_DEEPSEEK_FIXTURE_API_KEY"},
	}}
	effective := input.Effective()
	if len(effective.Models) != 3 || effective.APIKey != "main-fixture-key" {
		t.Fatal("registered model configuration changed the main provider")
	}
	if effective.Models[0].ResolvedAPIKey() != "deepseek-fixture-key" {
		t.Fatal("registered model did not resolve its own trimmed environment credential")
	}
	if effective.Models[1].ResolvedAPIKey() != "" || effective.Models[2].ResolvedAPIKey() != "" {
		t.Fatal("a missing or disabled registered model borrowed another provider credential")
	}
	if effective.Models[0].Model != "deepseek-flash" || effective.Models[0].BaseURL != "https://api.deepseek.com/v1" {
		t.Fatal("registered model identity or endpoint changed")
	}
	for _, encode := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
		encoded, err := encode(effective)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "deepseek-fixture-key") {
			t.Fatal("registered provider credential was exposed by configuration serialization")
		}
	}
}

func TestRegisteredModelYAMLDecodesWithoutAcceptingInlineCredentials(t *testing.T) {
	t.Setenv("YIA_REGISTERED_YAML_FIXTURE_API_KEY", "")
	var conf GlobalConfig
	if err := yaml.Unmarshal([]byte(`ai:
  enabled: true
  models:
    - id: deepseek
      name: DeepSeek
      enabled: true
      protocol: chat_completions
      base_url: https://api.deepseek.com/v1
      model: deepseek-flash
      api_key_env: YIA_REGISTERED_YAML_FIXTURE_API_KEY
      api_key: inline-fixture-key
`), &conf); err != nil {
		t.Fatal(err)
	}
	effective := conf.AI.Effective()
	if len(effective.Models) != 1 {
		t.Fatal("ai.models YAML was not decoded")
	}
	model := effective.Models[0]
	if !model.Enabled || model.ID != "deepseek" || model.Name != "DeepSeek" || model.Protocol != "chat_completions" || model.Model != "deepseek-flash" || model.APIKeyEnv != "YIA_REGISTERED_YAML_FIXTURE_API_KEY" {
		t.Fatal("registered model YAML fields were not preserved")
	}
	if model.ResolvedAPIKey() != "" {
		t.Fatal("registered model accepted an inline YAML credential")
	}
}

func TestRegisteredModelEffectiveRechecksItsOwnEnvironmentAndDisabledState(t *testing.T) {
	t.Setenv("YIA_REGISTERED_REFRESH_FIXTURE_API_KEY", "first-fixture-key")
	conf := AIConfig{Models: []AIRegisteredModelConfig{{Enabled: true, ID: "deepseek", APIKeyEnv: "YIA_REGISTERED_REFRESH_FIXTURE_API_KEY"}}}
	first := conf.Effective()
	if first.Models[0].ResolvedAPIKey() != "first-fixture-key" {
		t.Fatal("initial environment credential was not resolved")
	}
	t.Setenv("YIA_REGISTERED_REFRESH_FIXTURE_API_KEY", "second-fixture-key")
	second := first.Effective()
	if second.Models[0].ResolvedAPIKey() != "second-fixture-key" {
		t.Fatal("registered model retained a stale environment credential")
	}
	second.Models[0].Enabled = false
	disabled := second.Effective()
	if disabled.Models[0].ResolvedAPIKey() != "" {
		t.Fatal("disabled registered model retained its credential")
	}
}

func TestLegacyAIConfigurationDoesNotCreateRegisteredModels(t *testing.T) {
	t.Setenv(consts.AIKeyEnv, "legacy-fixture-key")
	var conf GlobalConfig
	if err := yaml.Unmarshal([]byte("ai:\n  enabled: true\n  model: legacy-model\n"), &conf); err != nil {
		t.Fatal(err)
	}
	effective := conf.AI.Effective()
	if len(effective.Models) != 0 || effective.Model != "legacy-model" || effective.APIKey != "legacy-fixture-key" {
		t.Fatal("existing configuration was changed by registered model support")
	}
}
