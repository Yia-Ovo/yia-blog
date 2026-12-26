package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudyKnowledgeOnlyIncludesAuthorizedSubdirAndPrefersCurrentMemory(t *testing.T) {
	root := t.TempDir()
	for rel, text := range map[string]string{
		".private/06-求职简历/广西公安AI职位备考/公考长期记忆.md": "公考训练最新接续点：已答164，待答165—167。",
		".private/06-求职简历/广西公安AI职位备考/聊天打卡记录.md": "公考旧接续点：已答61，待答62—64。",
		".private/06-求职简历/当前简历/简历.md":           "公考秘密简历，不能纳入资料。",
		".private/06-求职简历/求职上下文.md":             "公考求职背景，不能纳入资料。",
		".private/02-面试资料/README.md":            "Go模拟面试接续点，不能当公考接续点。",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := AIKnowledgeFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.Contains(path, "当前简历") || strings.HasSuffix(path, "求职上下文.md") {
			t.Fatalf("unrelated private data included: %s", path)
		}
	}
	r := NewAIKnowledgeFileRepo(root)
	sources, err := r.Search(context.Background(), "公考备考 当前接续点 继续")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) == 0 || sources[0].Path != ".private/06-求职简历/广西公安AI职位备考/公考长期记忆.md" || !strings.Contains(sources[0].Excerpt, "164") {
		t.Fatalf("current exam memory not first: %+v", sources)
	}
	interview, err := r.Search(context.Background(), "Go模拟面试")
	if err != nil {
		t.Fatal(err)
	}
	if len(interview) == 0 || interview[0].Path != ".private/02-面试资料/README.md" {
		t.Fatalf("interview entry changed: %+v", interview)
	}
}
