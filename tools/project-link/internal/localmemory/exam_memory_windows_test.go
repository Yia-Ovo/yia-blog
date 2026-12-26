package localmemory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestExamMemoryWindowsRejectsDirectoryJunction(t *testing.T) {
	for _, kind := range []string{"root", "parent"} {
		t.Run(kind, func(t *testing.T) {
			binding, record, path := examMemoryFixture(t)
			var target, link string
			if kind == "root" {
				saveMemoryFixture(t, path, record)
				target, link = binding.LocalRoot, filepath.Join(t.TempDir(), "linked-root")
				binding.LocalRoot = link
			} else {
				target = t.TempDir()
				saveMemoryFixture(t, filepath.Join(target, "06-求职简历", "广西公安AI职位备考", "公考长期记忆.json"), record)
				link = filepath.Join(binding.LocalRoot, ".private")
			}
			command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "New-Item -ItemType Junction -Path $env:YIA_EXAM_TEST_JUNCTION -Target $env:YIA_EXAM_TEST_TARGET -ErrorAction Stop | Out-Null")
			command.Env = append(os.Environ(), "YIA_EXAM_TEST_JUNCTION="+link, "YIA_EXAM_TEST_TARGET="+target)
			command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if output, err := command.CombinedOutput(); err != nil {
				t.Skipf("environment cannot create directory junction: %v %s", err, output)
			}
			reference, err := ReadExamReference(binding)
			if err == nil || reference.Present || strings.Contains(reference.Text, record.Memory) {
				t.Fatalf("directory junction followed: %+v %v", reference, err)
			}
		})
	}
}
