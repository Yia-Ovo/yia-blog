package config

import (
	"blog-server/common/consts"
	"encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestWebSearchConfigDefaultsExplicitDisableAndKeyProtection(t *testing.T) {
	t.Setenv(consts.AIWebSearchKeyEnv, "search-secret-key")
	effective := (AIConfig{}).Effective()
	if !effective.WebSearch.IsEnabled() || effective.WebSearch.Provider != consts.AIWebSearchProviderDuckDuckGo || effective.WebSearch.MaxResults != consts.AIWebSearchMaxResults || effective.WebSearch.APIKey != "search-secret-key" {
		t.Fatalf("unexpected web search defaults: %+v", effective.WebSearch)
	}
	data, err := json.Marshal(effective)
	if err != nil || strings.Contains(string(data), "search-secret-key") {
		t.Fatal("web search API key leaked into JSON")
	}
	var disabled AIConfig
	if err := yaml.Unmarshal([]byte("web_search:\n  enabled: false\n  provider: tavily\n  max_results: 20\n"), &disabled); err != nil {
		t.Fatal(err)
	}
	disabled = disabled.Effective()
	if disabled.WebSearch.IsEnabled() || disabled.WebSearch.Provider != consts.AIWebSearchProviderTavily || disabled.WebSearch.MaxResults != 8 {
		t.Fatalf("unexpected explicit web search config: %+v", disabled.WebSearch)
	}
}
