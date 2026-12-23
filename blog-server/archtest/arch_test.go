package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestDDDArchitectureGuardrails 静态校验 blog-server 的 DDD 四层单向依赖约束与历史技术债棘轮。
// 放在独立包 archtest 中，可在 `go test ./...` 中自动执行，且不耦合业务包编译。
func TestDDDArchitectureGuardrails(t *testing.T) {
	serverRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve blog-server root: %v", err)
	}

	type layerRule struct {
		name           string
		dirPrefix      string
		forbiddenExact []string
		forbiddenPref  []string
	}

	// 零容忍跨层黑名单（严格前向单向依赖，严禁任何例外）
	hardRules := []layerRule{
		{
			name:      "domain must not depend on outer layers or runtime transports",
			dirPrefix: "domain/",
			forbiddenExact: []string{
				"blog-server/infra/repo",
				"blog-server/ioc",
				"blog-server/middleware",
				"github.com/gin-gonic/gin",
			},
			forbiddenPref: []string{
				"blog-server/api/",
				"blog-server/app/",
				"github.com/redis/go-redis/",
			},
		},
		{
			name:      "app/service must not depend on HTTP/Gin/Infra/IOC/ORM/Redis",
			dirPrefix: "app/service/",
			forbiddenExact: []string{
				"blog-server/api/handler",
				"blog-server/api/router",
				"blog-server/ioc",
				"blog-server/middleware",
				"github.com/gin-gonic/gin",
				"gorm.io/gorm",
			},
			forbiddenPref: []string{
				"blog-server/infra/",
				"github.com/redis/go-redis/",
			},
		},
		{
			name:      "api/handler must not bypass app/service to touch domain/infra/ioc",
			dirPrefix: "api/handler/",
			forbiddenExact: []string{
				"blog-server/domain/repo",
				"blog-server/domain/service",
				"blog-server/ioc",
				"gorm.io/gorm",
			},
			forbiddenPref: []string{
				"blog-server/infra/",
				"github.com/redis/go-redis/",
			},
		},
		{
			name:      "infra/repo must not depend on api, app, domain/service, ioc, middleware, or gin",
			dirPrefix: "infra/repo/",
			forbiddenExact: []string{
				"blog-server/domain/service",
				"blog-server/ioc",
				"blog-server/middleware",
				"github.com/gin-gonic/gin",
			},
			forbiddenPref: []string{
				"blog-server/api/",
				"blog-server/app/",
			},
		},
		{
			name:      "api/dto must stay pure data contracts without internal or framework dependencies",
			dirPrefix: "api/dto/",
			forbiddenExact: []string{
				"github.com/gin-gonic/gin",
				"gorm.io/gorm",
			},
			forbiddenPref: []string{
				"blog-server/",
				"github.com/redis/go-redis/",
			},
		},
	}

	// 历史耦合棘轮（只减不增）：
	// 新建 domain 文件严禁引入 infra/model 或 gorm.io/gorm；
	// 新建 app/service 文件严禁直接耦合 api/dto（必须使用独立 Command，参见 CLAUDE.md）。
	type ratchetRule struct {
		name      string
		dirPrefix string
		importSet map[string]bool
		allowlist map[string]bool
	}

	ratchets := []ratchetRule{
		{
			name:      "domain must not add new dependencies on infra/model or gorm.io/gorm",
			dirPrefix: "domain/",
			importSet: map[string]bool{
				"blog-server/infra/model": true,
				"gorm.io/gorm":            true,
			},
			allowlist: map[string]bool{
				"domain/do/comment_do.go":                  true,
				"domain/repo/admin_repo.go":                true,
				"domain/repo/article_repo.go":              true,
				"domain/repo/category_repo.go":             true,
				"domain/repo/comment_repo.go":              true,
				"domain/repo/user_repo.go":                 true,
				"domain/service/article_domain_service.go": true,
				"domain/service/user_domain_service.go":    true,
			},
		},
		{
			name:      "app/service must not add new direct coupling to api/dto (use Command structs)",
			dirPrefix: "app/service/",
			importSet: map[string]bool{
				"blog-server/api/dto": true,
			},
			allowlist: map[string]bool{
				"app/service/admin_app_service.go":                        true,
				"app/service/ai_app_service.go":                           true,
				"app/service/ai_bridge_app_service.go":                    true,
				"app/service/ai_bridge_attachment_app_service.go":         true,
				"app/service/ai_bridge_attachment_preview_app_service.go": true,
				"app/service/ai_bridge_review_app_service.go":             true,
				"app/service/ai_fork_app_service.go":                      true,
				"app/service/ai_import_app_service.go":                    true,
				"app/service/ai_workspace_app_service.go":                 true,
				"app/service/appearance_app_service.go":                   true,
				"app/service/article_app_service.go":                      true,
				"app/service/article_image_app_service.go":                true,
				"app/service/article_management_app_service.go":           true,
				"app/service/avatar_app_service.go":                       true,
				"app/service/category_app_service.go":                     true,
				"app/service/comment_app_service.go":                      true,
				"app/service/comment_moderation_app_service.go":           true,
				"app/service/news_app_service.go":                         true,
				"app/service/traffic_app_service.go":                      true,
				"app/service/user_app_service.go":                         true,
				"app/service/weather_app_service.go":                      true,
			},
		},
	}

	skipDirs := map[string]bool{
		".git":       true,
		".agents":    true,
		".codex":     true,
		"archtest":   true,
		"assets":     true,
		"config":     true,
		"logs":       true,
		"migrations": true,
		"tools":      true,
		"uploads":    true,
	}

	fset := token.NewFileSet()
	ratchetHits := make([]map[string]bool, len(ratchets))
	for i := range ratchets {
		ratchetHits[i] = make(map[string]bool)
	}

	var violations []string

	err = filepath.WalkDir(serverRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relPath, err := filepath.Rel(serverRoot, path)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relPath)
		if d.IsDir() {
			if rel != "." && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}

		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			violations = append(violations, rel+": parse failed: "+err.Error())
			return nil
		}

		for _, spec := range parsed.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}

			for _, rule := range hardRules {
				if !strings.HasPrefix(rel, rule.dirPrefix) {
					continue
				}
				if matchesForbidden(imp, rule.forbiddenExact, rule.forbiddenPref) {
					violations = append(violations, rel+" imports forbidden "+imp+" ("+rule.name+")")
				}
			}

			for i, ratchet := range ratchets {
				if !strings.HasPrefix(rel, ratchet.dirPrefix) {
					continue
				}
				if !ratchet.importSet[imp] {
					continue
				}
				if ratchet.allowlist[rel] {
					ratchetHits[i][rel] = true
				} else {
					violations = append(violations, rel+" introduces disallowed legacy import "+imp+" ("+ratchet.name+")")
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk blog-server failed: %v", err)
	}

	// 检查棘轮白名单中是否有已清理掉的文件，督促白名单只缩不扩。
	for i, ratchet := range ratchets {
		for allowed := range ratchet.allowlist {
			if !ratchetHits[i][allowed] {
				violations = append(violations, allowed+" no longer needs legacy ratchet allowlist entry ("+ratchet.name+"); please remove it from archtest/arch_test.go")
			}
		}
	}

	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("DDD architecture guardrail violations (%d):\n  - %s", len(violations), strings.Join(violations, "\n  - "))
	}
}

func matchesForbidden(imp string, exact, prefixes []string) bool {
	for _, e := range exact {
		if imp == e {
			return true
		}
	}
	for _, p := range prefixes {
		if strings.HasPrefix(imp, p) {
			return true
		}
	}
	return false
}
