package config

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// AIRegisteredModelConfig 由服务器配置独立模型，密钥只能引用环境变量。
type AIRegisteredModelConfig struct {
	Enabled   bool   `yaml:"enabled"`
	ID        string `yaml:"id"`
	Name      string `yaml:"name"`
	Protocol  string `yaml:"protocol"`
	BaseURL   string `yaml:"base_url"`
	Model     string `yaml:"model"`
	APIKeyEnv string `yaml:"api_key_env"`
	apiKey    string
}

var aiRegisteredKeyEnv = regexp.MustCompile(`^YIA_[A-Z0-9_]{1,100}_API_KEY$`)

func (c AIRegisteredModelConfig) effective() AIRegisteredModelConfig {
	c.ID = strings.TrimSpace(c.ID)
	c.Name = strings.TrimSpace(c.Name)
	c.Model = strings.TrimSpace(c.Model)
	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.APIKeyEnv = strings.TrimSpace(c.APIKeyEnv)
	c.apiKey = ""
	if c.Enabled && aiRegisteredKeyEnv.MatchString(c.APIKeyEnv) {
		c.apiKey = strings.TrimSpace(os.Getenv(c.APIKeyEnv))
	}
	return c
}

// ResolvedAPIKey 只供启动装配使用，JSON 和 YAML 不导出真实凭据。
func (c AIRegisteredModelConfig) ResolvedAPIKey() string { return c.apiKey }

// ValidateProvider 检查服务端配置的协议与目标地址，不把凭据放进错误消息。
func (c AIRegisteredModelConfig) ValidateProvider() error {
	if !aiRegisteredKeyEnv.MatchString(c.APIKeyEnv) || c.apiKey == "" {
		return errors.New("扩展模型未配置独立环境密钥")
	}
	switch c.Protocol {
	case "responses", "chat_completions", "gemini", "messages":
	default:
		return errors.New("扩展模型接口协议无效")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return errors.New("扩展模型服务地址无效")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")) {
		return errors.New("扩展模型服务地址须使用HTTPS")
	}
	return nil
}
