package main

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

// staticConfiguration 只读取静态检查需要的字段，不启动应用配置、日志或远程连接。
type staticConfiguration struct {
	Server struct {
		Host     string        `yaml:"http_host"`
		Port     int           `yaml:"http_port"`
		Env      string        `yaml:"env"`
		Pprof    bool          `yaml:"enable_pprof"`
		Shutdown time.Duration `yaml:"shutdown_timeout"`
	} `yaml:"server"`
	Gin struct {
		Mode string `yaml:"mode"`
		CORS struct {
			Enabled     bool     `yaml:"enabled"`
			Origins     []string `yaml:"allow_origins"`
			Credentials bool     `yaml:"allow_credentials"`
		} `yaml:"cors"`
	} `yaml:"gin"`
	Mysql *struct {
		Host     string `yaml:"host"`
		Port     int    `yaml:"port"`
		User     string `yaml:"user"`
		Database string `yaml:"database"`
	} `yaml:"mysql"`
	Redis struct {
		Addr  string        `yaml:"addr"`
		DB    int           `yaml:"db_index"`
		Dial  time.Duration `yaml:"dial_timeout"`
		Read  time.Duration `yaml:"read_timeout"`
		Write time.Duration `yaml:"write_timeout"`
	} `yaml:"redis"`
	JWT struct {
		User   string        `yaml:"custom_secret"`
		Admin  string        `yaml:"admin_secret"`
		Expire time.Duration `yaml:"expire_hour"`
	} `yaml:"jwt"`
	AI struct {
		Enabled bool `yaml:"enabled"`
		Models  []struct {
			Enabled  bool   `yaml:"enabled"`
			ID       string `yaml:"id"`
			Protocol string `yaml:"protocol"`
			URL      string `yaml:"base_url"`
			Model    string `yaml:"model"`
			KeyEnv   string `yaml:"api_key_env"`
		} `yaml:"models"`
	} `yaml:"ai"`
}

var staticKeyEnv = regexp.MustCompile(`^YIA_[A-Z0-9_]{1,100}_API_KEY$`)
var staticModelID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func inspectConfiguration(path string) report {
	r := report{CheckedAt: time.Now().Format(time.RFC3339), Scope: "只读静态配置检查；未连接数据库、Redis、模型或网站，未创建目录；不代表服务可用性", Checks: []check{}}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		r.add("config", "fail", "配置必须是存在且不超过2MiB的普通文件；原文未输出")
		return r
	}
	f, err := os.Open(path)
	if err != nil {
		r.add("config", "fail", "配置读取失败；原文未输出")
		return r
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(raw) > 2<<20 {
		r.add("config", "fail", "配置读取失败或超限；原文未输出")
		return r
	}
	var c staticConfiguration
	if yaml.Unmarshal(raw, &c) != nil {
		r.add("config", "fail", "YAML缩进、重复字段或类型无效；原文和解析错误未输出")
		return r
	}
	add := func(name string, valid bool, detail string) {
		status := "pass"
		if !valid {
			status = "fail"
		}
		r.add(name, status, detail)
	}
	ip := net.ParseIP(c.Server.Host)
	add("server.listen", c.Server.Env == "prod" && ip != nil && ip.IsLoopback() && c.Server.Port > 0 && c.Server.Port <= 65535, "生产环境应使用回环IP和合法端口")
	add("server.pprof", !c.Server.Pprof, "生产环境必须关闭pprof")
	add("server.shutdown", c.Server.Shutdown >= 0, "关闭期限须为带单位的非负时长；零值使用运行时默认值")
	add("gin.mode", c.Gin.Mode == "release", "生产环境应使用release模式")
	add("mysql.fields", c.Mysql != nil && c.Mysql.Host != "" && c.Mysql.User != "" && c.Mysql.Database != "" && c.Mysql.Port > 0 && c.Mysql.Port <= 65535, "MySQL必须配置主机、用户名、数据库和合法端口；未连接")
	host, port, splitErr := net.SplitHostPort(c.Redis.Addr)
	redisPort, portErr := strconv.Atoi(port)
	add("redis.fields", splitErr == nil && portErr == nil && host != "" && redisPort > 0 && redisPort <= 65535 && c.Redis.DB >= 0, "Redis必须配置合法地址和非负数据库编号；未连接")
	add("redis.timeouts", c.Redis.Dial >= 0 && c.Redis.Read >= 0 && c.Redis.Write >= 0, "Redis超时须为非负时长；零值使用运行时默认值")
	secretOK := func(value string) bool {
		return len(strings.TrimSpace(value)) >= 32 && !strings.Contains(strings.ToUpper(value), "REPLACE_")
	}
	add("jwt.secrets", secretOK(c.JWT.User) && secretOK(c.JWT.Admin) && c.JWT.User != c.JWT.Admin, "用户与管理员密钥应各至少32字节、不同且不是模板占位符；内容未输出")
	add("jwt.expire", c.JWT.Expire > 0, "JWT有效期必须为带单位的正时长")
	corsOK := true
	if c.Gin.CORS.Enabled {
		corsOK = len(c.Gin.CORS.Origins) > 0
		for _, origin := range c.Gin.CORS.Origins {
			if origin == "*" {
				corsOK = corsOK && !c.Gin.CORS.Credentials
				continue
			}
			_, err := parseOrigin(origin)
			corsOK = corsOK && err == nil
		}
	}
	add("gin.cors", corsOK, "CORS来源应为合法来源地址；携带凭据时禁止通配来源")
	if c.AI.Enabled {
		seen := map[string]bool{}
		for index, model := range c.AI.Models {
			if !model.Enabled {
				continue
			}
			name := fmt.Sprintf("ai.models[%d]", index)
			protocolOK := model.Protocol == "responses" || model.Protocol == "chat_completions" || model.Protocol == "gemini" || model.Protocol == "messages"
			u, err := url.Parse(model.URL)
			urlOK := err == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Opaque == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()))
			add(name+".fields", staticModelID.MatchString(model.ID) && !seen[model.ID] && strings.TrimSpace(model.Model) != "" && protocolOK && urlOK && staticKeyEnv.MatchString(model.KeyEnv), "启用模型必须有唯一标识、受支持协议、安全地址、型号和独立环境密钥名；不验证远程可用性")
			seen[model.ID] = true
			if staticKeyEnv.MatchString(model.KeyEnv) {
				value, present := os.LookupEnv(model.KeyEnv)
				add(name+".key_present", present && strings.TrimSpace(value) != "", "指定环境密钥必须存在且非空；不输出密钥、不向服务商发送")
			}
		}
	}
	return r
}
