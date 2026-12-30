package archtest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type architectureFile struct {
	path, pkg            string
	imports, osSelectors []string
}

// 上限是第1阶段核实的精确历史边界，不是活动例外；活动baseline只能取其子集。
// 每批消债应同步收紧上限及digest，不能通过更新活动JSON引入新的允许路径。
const architectureCeilingSHA256 = "95e8f6c8fb099280a060dba231a4f2f092bf0657377eb8489cc2c5b04bad9764"

func readArchitectureCeiling(path string) (architectureBaseline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return architectureBaseline{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != architectureCeilingSHA256 {
		return architectureBaseline{}, fmt.Errorf("architecture ceiling changed without an explicit guard update")
	}
	return readArchitectureBaseline(path)
}

func validateArchitectureCeiling(baseline, ceiling architectureBaseline) error {
	allowed := map[string]bool{}
	for _, item := range ceiling.Imports {
		allowed[importKey(item)] = true
	}
	for _, item := range ceiling.Paths {
		allowed[pathKey(item)] = true
	}
	for _, item := range baseline.Imports {
		if !allowed[importKey(item)] {
			return fmt.Errorf("legacy import exceeds the reviewed ceiling: %s", importKey(item))
		}
	}
	for _, item := range baseline.Paths {
		if !allowed[pathKey(item)] {
			return fmt.Errorf("legacy path exceeds the reviewed ceiling: %s", pathKey(item))
		}
	}
	return nil
}

func collectArchitectureFiles(root string) ([]architectureFile, error) {
	skip := map[string]bool{".git": true, ".agents": true, ".codex": true, ".gocache": true, ".review-commit-prep": true,
		"archtest": true, "assets": true, "logs": true, "migrations": true, "tools": true, "uploads": true}
	var files []architectureFile
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel != "." && skip[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		pkg := "blog-server"
		if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." {
			pkg += "/" + dir
		}
		file := architectureFile{path: rel, pkg: pkg}
		osAlias := ""
		for _, spec := range parsed.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("invalid import in %s: %w", rel, err)
			}
			file.imports = append(file.imports, imp)
			if imp == "os" {
				osAlias = "os"
				if spec.Name != nil {
					osAlias = spec.Name.Name
				}
				if osAlias == "." {
					file.osSelectors = append(file.osSelectors, "dot-import")
				}
			}
		}
		if osAlias != "" && osAlias != "." && osAlias != "_" {
			ast.Inspect(parsed, func(node ast.Node) bool {
				selector, ok := node.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := selector.X.(*ast.Ident)
				if ok && ident.Name == osAlias && !allowedOSSelector(selector.Sel.Name) {
					file.osSelectors = append(file.osSelectors, selector.Sel.Name)
				}
				return true
			})
		}
		sort.Strings(file.imports)
		files = append(files, file)
		return nil
	})
	return files, err
}

func readArchitectureBaseline(path string) (architectureBaseline, error) {
	file, err := os.Open(path)
	if err != nil {
		return architectureBaseline{}, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var baseline architectureBaseline
	if err := decoder.Decode(&baseline); err != nil {
		return baseline, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return baseline, fmt.Errorf("baseline must contain one JSON document")
	}
	seen := map[string]bool{}
	for _, item := range baseline.Imports {
		key := importKey(item)
		if !isLegacyImportCandidate(item.File, item.Import) || seen[key] {
			return baseline, fmt.Errorf("invalid or duplicate legacy import: %s", key)
		}
		seen[key] = true
	}
	for _, item := range baseline.Paths {
		key := pathKey(item)
		rule, ok := architectureRuleFor(item.File)
		if !ok || len(item.Chain) < 2 || !forbiddenIndirectTarget(rule, item.Chain[len(item.Chain)-1]) || seen[key] {
			return baseline, fmt.Errorf("invalid or duplicate legacy path: %s", key)
		}
		seen[key] = true
	}
	return baseline, nil
}

func evaluateArchitecture(files []architectureFile, baseline architectureBaseline) ([]string, architectureBaseline) {
	graph := map[string]map[string]bool{}
	for _, file := range files {
		if graph[file.pkg] == nil {
			graph[file.pkg] = map[string]bool{}
		}
		for _, imp := range file.imports {
			graph[file.pkg][imp] = true
		}
	}
	allowedImports, allowedPaths := map[string]bool{}, map[string]bool{}
	for _, item := range baseline.Imports {
		allowedImports[importKey(item)] = true
	}
	for _, item := range baseline.Paths {
		allowedPaths[pathKey(item)] = true
	}
	hits, violations, pathsSeen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	current := architectureBaseline{Imports: []legacyImport{}, Paths: []legacyPath{}}
	for _, file := range files {
		rule, ok := architectureRuleFor(file.path)
		if !ok {
			continue
		}
		for _, imp := range file.imports {
			if matchesArchitectureImport(imp, rule) {
				violations[file.path+" imports forbidden "+imp+" ("+rule.name+")"] = true
			}
			if isLegacyImportCandidate(file.path, imp) {
				item := legacyImport{File: file.path, Import: imp}
				current.Imports = append(current.Imports, item)
				key := importKey(item)
				if allowedImports[key] {
					hits[key] = true
				} else {
					violations["new legacy dependency: "+key] = true
				}
			}
			if forbiddenIndirectTarget(rule, imp) || !canTraceArchitecturePackage(rule, imp) {
				continue
			}
			traceArchitecturePaths(graph, rule, []string{imp}, map[string]bool{}, func(chain []string) {
				item := legacyPath{File: file.path, Chain: chain}
				key := pathKey(item)
				if pathsSeen[key] {
					return
				}
				pathsSeen[key] = true
				current.Paths = append(current.Paths, item)
				if allowedPaths[key] {
					hits[key] = true
				} else {
					violations["new transitive dependency: "+key] = true
				}
			})
		}
		if rule.prefix == "app/service/" || rule.prefix == "api/handler/" {
			for _, name := range file.osSelectors {
				violations[file.path+" accesses os."+name+" outside an infrastructure adapter"] = true
			}
		}
	}
	for key := range allowedImports {
		if !hits[key] {
			violations["remove cleared legacy import: "+key] = true
		}
	}
	for key := range allowedPaths {
		if !hits[key] {
			violations["remove cleared legacy path: "+key] = true
		}
	}
	sort.Slice(current.Imports, func(i, j int) bool { return importKey(current.Imports[i]) < importKey(current.Imports[j]) })
	sort.Slice(current.Paths, func(i, j int) bool { return pathKey(current.Paths[i]) < pathKey(current.Paths[j]) })
	result := make([]string, 0, len(violations))
	for message := range violations {
		result = append(result, message)
	}
	sort.Strings(result)
	return result, current
}

func traceArchitecturePaths(graph map[string]map[string]bool, rule architectureRule, chain []string, seen map[string]bool, emit func([]string)) {
	pkg := chain[len(chain)-1]
	if seen[pkg] {
		return
	}
	seen[pkg] = true
	defer delete(seen, pkg)
	imports := make([]string, 0, len(graph[pkg]))
	for imp := range graph[pkg] {
		imports = append(imports, imp)
	}
	sort.Strings(imports)
	for _, imp := range imports {
		next := append(append([]string{}, chain...), imp)
		if forbiddenIndirectTarget(rule, imp) {
			emit(next)
			continue
		}
		if canTraceArchitecturePackage(rule, imp) {
			traceArchitecturePaths(graph, rule, next, seen, emit)
		}
	}
}
