//go:build windows

package repo

import (
	"blog-server/domain/do"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStudyMemoryFileRejectsAncestorJunction(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "linked-ancestor")
	if output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Fatalf("create owned temporary junction: %v: %s", err, output)
	}
	defer os.Remove(link)
	r := NewAIStudyMemoryFileRepo(filepath.Join(link, "memory"))
	called := false
	err := r.Update(context.Background(), 1, studyTestKey, func(*do.AIStudyMemory) error { called = true; return nil })
	if err == nil || called {
		t.Fatal("ancestor junction was followed")
	}
	if _, err := os.Stat(filepath.Join(outside, "memory")); !os.IsNotExist(err) {
		t.Fatal("created state outside the real training directory")
	}
}
