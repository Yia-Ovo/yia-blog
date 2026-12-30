package archtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkExtendedArchitecture 追踪公共包绕行，并将历史依赖按文件和完整路径冻结。
func checkExtendedArchitecture(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	files, err := collectArchitectureFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := readArchitectureBaseline(filepath.Join(root, "archtest", "legacy_dependencies.json"))
	if err != nil {
		t.Fatal(err)
	}
	ceiling, err := readArchitectureCeiling(filepath.Join(root, "archtest", "legacy_ceiling.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateArchitectureCeiling(baseline, ceiling); err != nil {
		t.Fatal(err)
	}
	violations, current := evaluateArchitecture(files, baseline)
	// 显式诊断只写指定的新文件；不会修改或重新生成守卫基线。
	if output := os.Getenv("YIA_ARCH_GUARD_REPORT"); output != "" {
		raw, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := file.Write(append(raw, '\n'))
		closeErr := file.Close()
		if writeErr != nil || closeErr != nil {
			t.Fatalf("write architecture report: %v; close: %v", writeErr, closeErr)
		}
	}
	if len(violations) != 0 {
		t.Fatalf("DDD extended guardrail violations (%d):\n  - %s", len(violations), strings.Join(violations, "\n  - "))
	}
}
