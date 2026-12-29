package config

import (
	"blog-server/common/consts"
	"os"
	"path/filepath"
	"strings"
)

// AIConfig 的目录不属于网站静态目录；管理员白名单为空时禁止使用。
type AIConfig struct {
	Enabled                  bool                      `yaml:"enabled"`
	BaseURL                  string                    `yaml:"base_url"`
	APIKey                   string                    `yaml:"api_key" json:"-"`
	Model                    string                    `yaml:"model"`
	Gemini                   AIGeminiConfig            `yaml:"gemini"`
	CC                       AICCConfig                `yaml:"cc"`
	Models                   []AIRegisteredModelConfig `yaml:"models"`
	WebSearch                AIWebSearchConfig         `yaml:"web_search"`
	AllowedAdminIDs          []uint64                  `yaml:"allowed_admin_ids"`
	AllowAllAdmins           bool                      `yaml:"allow_all_admins"`            // true 时启用账号均可聊天，仍不能自动读取个人资料。
	PrivateKnowledgeAdminIDs []uint64                  `yaml:"private_knowledge_admin_ids"` // 为空时不给任何账号资料权限。
	DataDir                  string                    `yaml:"data_dir"`
	SharedDir                string                    `yaml:"shared_dir"`
	KnowledgeDir             string                    `yaml:"knowledge_dir"`
	ImportsDir               string                    `yaml:"imports_dir"`
	BridgeDir                string                    `yaml:"bridge_dir"`
	WorkspaceDir             string                    `yaml:"workspace_dir"`
	WorkerEnabled            bool                      `yaml:"worker_enabled"`
	WorkerKey                string                    `yaml:"-" json:"-"`
	DailyLimit               int                       `yaml:"daily_limit"`
}

// AIGeminiConfig 仅由服务器配置普通API通道；默认关闭，不读取电脑Claude凭据。
type AIGeminiConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Protocol string `yaml:"protocol"`
	BaseURL  string `yaml:"base_url"`
	APIKey   string `yaml:"api_key" json:"-"`
	Model    string `yaml:"model"`
}

// AICCConfig 使用独立的CC格式API通道；默认关闭，不读取电脑Claude凭据。
type AICCConfig struct {
	Enabled bool   `yaml:"enabled"`
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key" json:"-"`
	Model   string `yaml:"model"`
}

// AIWebSearchConfig 控制云端 AI 的受控联网搜索；仅访问服务端固定白名单搜索源。
// Enabled 为 nil 时随 ai.enabled 默认启用零密钥公开引擎；显式设为 false 可完全关闭。
type AIWebSearchConfig struct {
	Enabled    *bool  `yaml:"enabled"`
	Provider   string `yaml:"provider"`
	APIKey     string `yaml:"api_key" json:"-"`
	MaxResults int    `yaml:"max_results"`
}

func (c AIWebSearchConfig) IsEnabled() bool {
	if c.Enabled == nil {
		return true
	}
	return *c.Enabled
}

// Effective 仅补充助手自身默认值；环境密钥优先于本地配置，禁用状态不会自动开启。
func (c AIConfig) Effective() AIConfig {
	// 扩展通道只读取明确指定的环境变量，不复用其它服务商凭据。
	if c.Models != nil {
		models := make([]AIRegisteredModelConfig, len(c.Models))
		for index, model := range c.Models {
			models[index] = model.effective()
		}
		c.Models = models
	}
	if c.SharedDir == "" && c.DataDir != "" {
		c.SharedDir = filepath.Join(filepath.Dir(c.DataDir), "shared")
	}
	if c.BridgeDir == "" && c.DataDir != "" {
		c.BridgeDir = filepath.Join(filepath.Dir(c.DataDir), "bridge")
	}
	c.WorkerKey = strings.TrimSpace(os.Getenv(consts.AIWorkerKeyEnv))
	if c.WorkspaceDir == "" && c.DataDir != "" {
		c.WorkspaceDir = filepath.Join(filepath.Dir(c.DataDir), "workspace")
	}
	if c.ImportsDir == "" && c.DataDir != "" {
		c.ImportsDir = filepath.Join(filepath.Dir(c.DataDir), "imports")
	}
	if key := strings.TrimSpace(os.Getenv(consts.AIKeyEnv)); key != "" {
		c.APIKey = key
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://anyrouter.top/v1"
	}
	if c.Model == "" {
		c.Model = "gpt-6.1-sol"
	}
	if key := strings.TrimSpace(os.Getenv(consts.AIGeminiKeyEnv)); key != "" {
		c.Gemini.APIKey = key
	}
	if c.Gemini.BaseURL == "" {
		c.Gemini.BaseURL = c.BaseURL
	}
	// 仅同一服务地址可复用密钥，另配服务商时必须显式提供独立凭据。
	if c.Gemini.APIKey == "" && strings.TrimRight(c.Gemini.BaseURL, "/") == strings.TrimRight(c.BaseURL, "/") {
		c.Gemini.APIKey = c.APIKey
	}
	if c.Gemini.Model == "" {
		c.Gemini.Model = "gemini-4-neon"
	}
	if c.Gemini.Protocol == "" {
		c.Gemini.Protocol = consts.AIProtocolGemini
	}
	if key := strings.TrimSpace(os.Getenv(consts.AICCKeyEnv)); key != "" {
		c.CC.APIKey = key
	}
	if c.CC.BaseURL == "" {
		c.CC.BaseURL = c.BaseURL
	}
	// 独立CC凭据优先；只在同址时依次复用默认通道、Neon通道凭据。
	if c.CC.APIKey == "" && strings.TrimRight(c.CC.BaseURL, "/") == strings.TrimRight(c.BaseURL, "/") {
		c.CC.APIKey = c.APIKey
	}
	if c.CC.APIKey == "" && strings.TrimRight(c.CC.BaseURL, "/") == strings.TrimRight(c.Gemini.BaseURL, "/") {
		c.CC.APIKey = c.Gemini.APIKey
	}
	if c.CC.Model == "" {
		c.CC.Model = "gemini-4-neon-cc-format"
	}
	if key := strings.TrimSpace(os.Getenv(consts.AIWebSearchKeyEnv)); key != "" {
		c.WebSearch.APIKey = key
	}
	c.WebSearch.Provider = strings.ToLower(strings.TrimSpace(c.WebSearch.Provider))
	switch c.WebSearch.Provider {
	case consts.AIWebSearchProviderDuckDuckGo, consts.AIWebSearchProviderTavily, consts.AIWebSearchProviderBrave:
	default:
		c.WebSearch.Provider = consts.AIWebSearchProviderDuckDuckGo
	}
	if c.WebSearch.MaxResults < 1 {
		c.WebSearch.MaxResults = consts.AIWebSearchMaxResults
	}
	if c.WebSearch.MaxResults > 8 {
		c.WebSearch.MaxResults = 8
	}
	if c.DailyLimit < 1 {
		c.DailyLimit = 50
	}
	if c.DailyLimit > 500 {
		c.DailyLimit = 500
	}
	return c
}
