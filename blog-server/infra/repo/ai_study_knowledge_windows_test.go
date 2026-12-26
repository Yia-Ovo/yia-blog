//go:build windows

package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudyKnowledgeRejectsAncestorDirectoryJunction(t *testing.T) {
	for _, parent := range []string{".private", ".private/06-求职简历"} {
		t.Run(parent, func(t *testing.T) {
			base := t.TempDir()
			root, outside := filepath.Join(base, "workspace"), filepath.Join(base, "other-private-data")
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			target := outside
			if parent == ".private" {
				target = filepath.Join(outside, "06-求职简历")
			}
			study := filepath.Join(target, "广西公安AI职位备考")
			if err := os.MkdirAll(study, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(study, "公考长期记忆.md"), []byte("不得读取外部公考秘密资料"), 0600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(root, filepath.FromSlash(parent))
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if parent == ".private" {
				target = outside
			}
			if output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
				t.Fatalf("create owned temporary junction: %v: %s", err, output)
			}
			paths, err := AIKnowledgeFiles(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range paths {
				if strings.Contains(path, "公考长期记忆") {
					t.Fatalf("ancestor junction escaped allowlist: %s", path)
				}
			}
		})
	}
}
