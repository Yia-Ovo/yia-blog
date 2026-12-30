package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func architectureFixture(t *testing.T, content map[string]string) []architectureFile {
	t.Helper()
	root := t.TempDir()
	for name, body := range content {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := collectArchitectureFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestArchitectureRejectsDirectOuterAndRuntimeDependencies(t *testing.T) {
	for _, fixture := range []struct{ path, imp string }{
		{"domain/service/example.go", "blog-server/app/service"}, {"domain/service/example.go", "net/http"},
		{"domain/service/example.go", "os"}, {"domain/repo/example.go", "database/sql"},
		{"app/service/example.go", "blog-server/infra/repo"}, {"app/service/example.go", "net/http"},
		{"api/handler/example.go", "blog-server/domain/service"}, {"infra/repo/example.go", "blog-server/api/dto"},
		{"api/dto/example.go", "blog-server/domain/do"},
	} {
		t.Run(fixture.path+"/"+fixture.imp, func(t *testing.T) {
			files := architectureFixture(t, map[string]string{fixture.path: "package example\nimport \"" + fixture.imp + "\"\n"})
			violations, _ := evaluateArchitecture(files, architectureBaseline{})
			if !strings.Contains(strings.Join(violations, "\n"), fixture.imp) {
				t.Fatalf("missing direct violation: %v", violations)
			}
		})
	}
}

func TestArchitectureAllowsPureURLNetworkErrorsAndOSClassification(t *testing.T) {
	files := architectureFixture(t, map[string]string{
		"domain/service/example.go": "package service\nimport \"net/url\"\nvar _ = url.URL{}\n",
		"app/service/example.go":    "package service\nimport (\"net\"; system \"os\")\nvar _ net.Error\nvar _ = system.ErrPermission\n",
	})
	violations, _ := evaluateArchitecture(files, architectureBaseline{})
	if len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestArchitectureRejectsAliasedDiskOperationsAndDotImports(t *testing.T) {
	for _, body := range []string{
		"package service\nimport disk \"os\"\nvar _ = disk.ReadFile\n",
		"package service\nimport . \"os\"\n",
		"package service\nimport \"os\"\nvar _ = os.Stdout\n",
	} {
		files := architectureFixture(t, map[string]string{"app/service/example.go": body})
		violations, _ := evaluateArchitecture(files, architectureBaseline{})
		if len(violations) == 0 {
			t.Fatalf("disk access accepted: %s", body)
		}
	}
}

func TestArchitectureFreezesExactLegacyImportsAndRequiresRemoval(t *testing.T) {
	baseline := architectureBaseline{Imports: []legacyImport{{File: "domain/repo/legacy.go", Import: "blog-server/infra/model"}}}
	legacy := "package repo\nimport \"blog-server/infra/model\"\n"
	files := architectureFixture(t, map[string]string{"domain/repo/legacy.go": legacy})
	violations, _ := evaluateArchitecture(files, baseline)
	if len(violations) != 0 {
		t.Fatal(violations)
	}
	files = architectureFixture(t, map[string]string{"domain/repo/legacy.go": legacy, "domain/repo/new.go": legacy})
	violations, _ = evaluateArchitecture(files, baseline)
	if !strings.Contains(strings.Join(violations, "\n"), "new legacy dependency: domain/repo/new.go") {
		t.Fatal(violations)
	}
	files = architectureFixture(t, map[string]string{"domain/repo/legacy.go": "package repo\n"})
	violations, _ = evaluateArchitecture(files, baseline)
	if !strings.Contains(strings.Join(violations, "\n"), "remove cleared legacy import") {
		t.Fatal(violations)
	}
	violations, _ = evaluateArchitecture(files, architectureBaseline{})
	if len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestArchitectureDetectsCommonPackageBypassAndExactNewRoutes(t *testing.T) {
	baseFiles := map[string]string{
		"domain/service/usecase.go": "package service\nimport \"blog-server/common/bridge\"\n",
		"common/bridge/bridge.go":   "package bridge\nimport \"blog-server/api/dto\"\n",
	}
	files := architectureFixture(t, baseFiles)
	violations, current := evaluateArchitecture(files, architectureBaseline{})
	if len(current.Paths) != 1 || !strings.Contains(strings.Join(violations, "\n"), "common/bridge -> blog-server/api/dto") {
		t.Fatal(violations, current)
	}
	violations, _ = evaluateArchitecture(files, current)
	if len(violations) != 0 {
		t.Fatal(violations)
	}
	baseFiles["common/bridge/bridge.go"] = "package bridge\nimport (\"blog-server/api/dto\";\"blog-server/common/newroute\")\n"
	baseFiles["common/newroute/route.go"] = "package newroute\nimport \"blog-server/api/dto\"\n"
	files = architectureFixture(t, baseFiles)
	violations, _ = evaluateArchitecture(files, current)
	if !strings.Contains(strings.Join(violations, "\n"), "new transitive dependency") {
		t.Fatal(violations)
	}
	baseFiles["common/bridge/bridge.go"] = "package bridge\n"
	delete(baseFiles, "common/newroute/route.go")
	files = architectureFixture(t, baseFiles)
	violations, _ = evaluateArchitecture(files, current)
	if !strings.Contains(strings.Join(violations, "\n"), "remove cleared legacy path") {
		t.Fatal(violations)
	}
}

func TestArchitectureTracksAppHandlerAndInfrastructureCommonBypasses(t *testing.T) {
	for _, fixture := range []struct{ source, target string }{
		{"app/service/usecase.go", "blog-server/api/dto"}, {"api/handler/handler.go", "blog-server/infra/model"},
		{"infra/repo/repo.go", "blog-server/api/dto"},
	} {
		files := architectureFixture(t, map[string]string{
			fixture.source:              "package example\nimport \"blog-server/common/convert\"\n",
			"common/convert/convert.go": "package convert\nimport \"" + fixture.target + "\"\n",
		})
		violations, current := evaluateArchitecture(files, architectureBaseline{})
		if len(current.Paths) != 1 || len(violations) == 0 {
			t.Fatal(violations, current)
		}
	}
}

func TestArchitectureNormalForwardTransitionsAndTestsDoNotTrigger(t *testing.T) {
	files := architectureFixture(t, map[string]string{
		"api/handler/handler.go":    "package handler\nimport \"blog-server/app/service\"\n",
		"app/service/service.go":    "package service\nimport \"blog-server/domain/service\"\n",
		"domain/service/service.go": "package service\nimport \"blog-server/domain/repo\"\n",
		"domain/repo/repo.go":       "package repo\nimport \"blog-server/domain/do\"\n", "domain/do/do.go": "package do\n",
		"domain/service/unsafe_test.go": "package service\nimport \"net/http\"\n",
	})
	violations, _ := evaluateArchitecture(files, architectureBaseline{})
	if len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestArchitectureBaselineRejectsUnknownDuplicateAndInvalidEntries(t *testing.T) {
	for _, body := range []string{
		`{"imports":[],"paths":[],"unknown":true}`,
		`{"imports":[{"file":"domain/new.go","import":"net/http"}],"paths":[]}`,
		`{"imports":[{"file":"domain/legacy.go","import":"gorm.io/gorm"},{"file":"domain/legacy.go","import":"gorm.io/gorm"}],"paths":[]}`,
		`{"imports":[],"paths":[{"file":"domain/example.go","chain":["blog-server/api/dto"]}]}`,
		`{"imports":[],"paths":[]} {}`,
	} {
		path := filepath.Join(t.TempDir(), "baseline.json")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readArchitectureBaseline(path); err == nil {
			t.Fatalf("invalid baseline accepted: %s", body)
		}
	}
}

func TestArchitectureCeilingRejectsNewExceptionsAndAllowsOnlySubsets(t *testing.T) {
	ceiling := architectureBaseline{Imports: []legacyImport{{File: "domain/repo/old.go", Import: "blog-server/infra/model"}},
		Paths: []legacyPath{{File: "app/service/old.go", Chain: []string{"blog-server/common/convert", "blog-server/api/dto"}}}}
	if err := validateArchitectureCeiling(architectureBaseline{}, ceiling); err != nil {
		t.Fatal(err)
	}
	if err := validateArchitectureCeiling(ceiling, ceiling); err != nil {
		t.Fatal(err)
	}
	for _, baseline := range []architectureBaseline{
		{Imports: []legacyImport{{File: "domain/repo/new.go", Import: "blog-server/infra/model"}}},
		{Paths: []legacyPath{{File: "app/service/old.go", Chain: []string{"blog-server/common/new", "blog-server/api/dto"}}}},
	} {
		if err := validateArchitectureCeiling(baseline, ceiling); err == nil {
			t.Fatal("new exception accepted")
		}
	}
}

func TestArchitectureCeilingDigestRejectsSilentBaselineExpansion(t *testing.T) {
	raw, err := os.ReadFile("legacy_ceiling.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ceiling.json")
	if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readArchitectureCeiling(path); err == nil {
		t.Fatal("changed ceiling accepted")
	}
}
