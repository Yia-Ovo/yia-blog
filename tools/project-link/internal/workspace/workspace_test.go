package workspace

import (
	"path/filepath"
	"strings"
	"testing"

	"yia-link/internal/protocol"
)

func TestWorkspaceRegistryAndPathIsolation(t *testing.T) {
	reg := NewRegistry()
	dir := t.TempDir()

	info, err := reg.Resolve("yia-blog", dir, "main")
	if err != nil {
		t.Fatalf("Resolve allowed project failed: %v", err)
	}
	if !strings.HasPrefix(info.WorkspaceID, "ws_") || !protocol.IsValidWorkspaceID(info.WorkspaceID) {
		t.Fatalf("invalid WorkspaceID: %q", info.WorkspaceID)
	}
	if protocol.ContainsLocalPathPattern(info.WorkspaceID) || protocol.ContainsLocalPathPattern(info.WorkspaceLabel) {
		t.Fatalf("workspace metadata leaked local path: id=%q label=%q", info.WorkspaceID, info.WorkspaceLabel)
	}

	// 同目录重复计算保持稳定一致。
	info2, err := reg.Resolve("yia-blog", dir, "main")
	if err != nil {
		t.Fatalf("second Resolve failed: %v", err)
	}
	if info2.WorkspaceID != info.WorkspaceID {
		t.Fatalf("WorkspaceID not deterministic: %q != %q", info2.WorkspaceID, info.WorkspaceID)
	}

	// 非白名单项目被拒绝。
	if _, err := reg.Resolve("untrusted-project", dir, ""); err == nil {
		t.Fatal("expected error for untrusted project")
	}

	// 路径穿越被拒绝。
	traversal := filepath.Join(dir, "..", filepath.Base(dir))
	if _, err := reg.Resolve("yia-blog", dir+"/../"+filepath.Base(dir), ""); err == nil {
		t.Fatalf("expected traversal rejection for %s", traversal)
	}
}
