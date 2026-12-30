package archtest

import "strings"

type architectureRule struct {
	name, prefix    string
	exact, prefixes []string
}
type legacyImport struct {
	File   string `json:"file"`
	Import string `json:"import"`
}
type legacyPath struct {
	File  string   `json:"file"`
	Chain []string `json:"chain"`
}
type architectureBaseline struct {
	Imports []legacyImport `json:"imports"`
	Paths   []legacyPath   `json:"paths"`
}

func architectureRules() []architectureRule {
	return []architectureRule{
		{name: "domain must not depend on outer layers or runtime transports", prefix: "domain/",
			exact:    []string{"blog-server/infra/repo", "blog-server/ioc", "blog-server/middleware", "github.com/gin-gonic/gin", "os", "net/http", "database/sql"},
			prefixes: []string{"blog-server/api/", "blog-server/app/", "github.com/redis/go-redis/"}},
		{name: "app/service must not depend on HTTP/Gin/Infra/IOC/ORM/Redis", prefix: "app/service/",
			exact:    []string{"blog-server/api/handler", "blog-server/api/router", "blog-server/ioc", "blog-server/middleware", "github.com/gin-gonic/gin", "gorm.io/gorm", "net/http", "database/sql"},
			prefixes: []string{"blog-server/infra/", "github.com/redis/go-redis/"}},
		{name: "api/handler must not bypass app/service to access runtime dependencies", prefix: "api/handler/",
			exact:    []string{"blog-server/domain/repo", "blog-server/domain/service", "blog-server/ioc", "gorm.io/gorm", "database/sql"},
			prefixes: []string{"blog-server/infra/", "github.com/redis/go-redis/"}},
		{name: "infra/repo must not depend on outer layers or domain/service", prefix: "infra/repo/",
			exact:    []string{"blog-server/domain/service", "blog-server/ioc", "blog-server/middleware", "github.com/gin-gonic/gin"},
			prefixes: []string{"blog-server/api/", "blog-server/app/"}},
		{name: "api/dto must remain pure data", prefix: "api/dto/",
			exact: []string{"github.com/gin-gonic/gin", "gorm.io/gorm"}, prefixes: []string{"blog-server/", "github.com/redis/go-redis/"}},
	}
}

func matchesArchitectureImport(imp string, rule architectureRule) bool {
	for _, forbidden := range rule.exact {
		if imp == forbidden {
			return true
		}
	}
	for _, prefix := range rule.prefixes {
		if strings.HasPrefix(imp, prefix) {
			return true
		}
	}
	return false
}
func architectureRuleFor(file string) (architectureRule, bool) {
	for _, rule := range architectureRules() {
		if strings.HasPrefix(file, rule.prefix) {
			return rule, true
		}
	}
	return architectureRule{}, false
}
func isLegacyImportCandidate(file, imp string) bool {
	return strings.HasPrefix(file, "domain/") && (imp == "blog-server/infra/model" || imp == "gorm.io/gorm") ||
		strings.HasPrefix(file, "app/service/") && imp == "blog-server/api/dto"
}
func forbiddenIndirectTarget(rule architectureRule, imp string) bool {
	// 本地层依赖与 ORM 数据类型参与包图；标准库运行时操作由直接规则/AST检查。
	// 不展开日志库内部的 os 等实现，避免把规范允许的统一日志当业务磁盘访问。
	if !strings.HasPrefix(imp, "blog-server/") && imp != "gorm.io/gorm" {
		return false
	}
	if matchesArchitectureImport(imp, rule) {
		return true
	}
	switch rule.prefix {
	case "domain/":
		return strings.HasPrefix(imp, "blog-server/infra/") || imp == "gorm.io/gorm"
	case "app/service/":
		return strings.HasPrefix(imp, "blog-server/api/")
	}
	return false
}

// 同层/公共包继续追踪；正常 Handler→App、App→Domain、Infra→Domain 边界停止。
// 外部库内部依赖不展开，避免把 net/url、net.Error 或统一日志误判为业务网络操作。
func canTraceArchitecturePackage(rule architectureRule, imp string) bool {
	if strings.HasPrefix(imp, "blog-server/common/") || imp == "blog-server/common" || imp == "blog-server/config" {
		return true
	}
	var prefix string
	switch rule.prefix {
	case "domain/":
		prefix = "blog-server/domain/"
	case "app/service/":
		prefix = "blog-server/app/"
	case "api/handler/":
		prefix = "blog-server/api/"
	case "infra/repo/":
		prefix = "blog-server/infra/"
	}
	return prefix != "" && strings.HasPrefix(imp, prefix)
}
func importKey(value legacyImport) string { return value.File + " imports " + value.Import }
func pathKey(value legacyPath) string {
	return value.File + " via " + strings.Join(value.Chain, " -> ")
}

// os 的纯错误分类允许 App/Handler 使用；环境、进程、磁盘操作由适配器承担。
func allowedOSSelector(name string) bool {
	switch name {
	case "ErrPermission", "ErrNotExist", "ErrExist", "ErrInvalid", "ErrClosed", "ErrNoDeadline", "ErrDeadlineExceeded",
		"IsPermission", "IsNotExist", "IsExist", "IsTimeout":
		return true
	}
	return false
}
