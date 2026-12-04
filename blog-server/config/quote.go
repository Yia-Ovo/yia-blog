package config

import (
	"blog-server/common/consts"
	"os"
	"strings"
	"time"
)

const (
	quoteBaseURLEnv       = "YIA_QUOTE_BASE_URL"
	quoteInternalTokenEnv = "YIA_QUOTE_INTERNAL_TOKEN"
	defaultQuoteBaseURL   = "http://127.0.0.1:8090"
)

// QuoteConfig 配置上游名言服务连接与缓存参数；默认关闭，内部令牌仅供服务端请求携带。
type QuoteConfig struct {
	Enabled       bool          `yaml:"enabled"`
	BaseURL       string        `yaml:"base_url"`
	InternalToken string        `yaml:"internal_token" json:"-"`
	Timeout       time.Duration `yaml:"timeout"`
	CacheTTL      time.Duration `yaml:"cache_ttl"`
}

// Effective 补充名言服务默认值并应用环境变量覆盖；环境变量优先于本地配置，禁用状态不会自动开启。
func (c QuoteConfig) Effective() QuoteConfig {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	if baseURL := strings.TrimSpace(os.Getenv(quoteBaseURLEnv)); baseURL != "" {
		c.BaseURL = baseURL
	}
	if c.BaseURL == "" {
		c.BaseURL = defaultQuoteBaseURL
	}
	c.InternalToken = strings.TrimSpace(c.InternalToken)
	if token := strings.TrimSpace(os.Getenv(quoteInternalTokenEnv)); token != "" {
		c.InternalToken = token
	}
	if c.Timeout <= 0 {
		c.Timeout = consts.QuoteHTTPTimeout
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = consts.QuoteCacheTTL
	}
	return c
}
