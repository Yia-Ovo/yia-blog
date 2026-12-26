package localmemory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"yia-link/internal/state"
)

func examMemoryFixture(t *testing.T) (state.Binding, ExamMemory, string) {
	t.Helper()
	root := t.TempDir()
	binding := state.Binding{LocalRoot: root, LinkID: "lnk_exammemory00001", Enabled: true}
	record := ExamMemory{Version: 1, LinkID: binding.LinkID, SourceNativeSessionID: "03fab8d5-b43b-45e6-8368-3c7c9c75d874", TargetModel: "gpt-6.1-sol", Memory: "已完成164；接续165–167。此为测试资料。"}
	return binding, record, filepath.Join(root, filepath.FromSlash(ExamMemoryRelativePath))
}
func saveMemoryFixture(t *testing.T, path string, record ExamMemory) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestExamMemoryIsolatedValidatedReferenceAndFullCanonicalDigest(t *testing.T) {
	binding, record, path := examMemoryFixture(t)
	saveMemoryFixture(t, path, record)
	first, err := ReadExamReference(binding)
	if err != nil || !first.Present || !strings.Contains(first.Text, "本机已核对历史") || !strings.Contains(first.Text, record.Memory) || !strings.Contains(first.Text, record.TargetModel) {
		t.Fatalf("valid memory unavailable: %+v %v", first, err)
	}
	raw, _ := json.MarshalIndent(record, "", "  ")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	same, err := ReadExamReference(binding)
	if err != nil || same.Digest != first.Digest {
		t.Fatal("JSON formatting changed effective digest")
	}
	record.TargetModel = "gpt-6.2-sol"
	saveMemoryFixture(t, path, record)
	changed, err := ReadExamReference(binding)
	if err != nil || changed.Digest == first.Digest {
		t.Fatal("full JSON identity not included in digest")
	}
	binding.LinkID = "lnk_another00000001"
	isolated, err := ReadExamReference(binding)
	if err == nil || isolated.Present || strings.Contains(isolated.Text, record.Memory) || strings.Contains(isolated.Text, record.SourceNativeSessionID) {
		t.Fatalf("other link contaminated reference: %+v %v", isolated, err)
	}
}

func TestExamMemoryMissingEmptyAndDeletionClearOldReference(t *testing.T) {
	binding, record, path := examMemoryFixture(t)
	absent, err := ReadExamReference(binding)
	if err != nil || absent.Present || !strings.Contains(absent.Text, "没有已核对") {
		t.Fatalf("missing memory state: %+v %v", absent, err)
	}
	saveMemoryFixture(t, path, record)
	before, err := ReadExamReference(binding)
	if err != nil {
		t.Fatal(err)
	}
	record.Memory = ""
	saveMemoryFixture(t, path, record)
	empty, err := ReadExamReference(binding)
	if err != nil || !empty.Present || !strings.Contains(empty.Text, "当前本机长期记忆：空") || empty.Digest == before.Digest {
		t.Fatalf("empty snapshot not authoritative: %+v %v", empty, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	deleted, err := ReadExamReference(binding)
	if err != nil || deleted.Digest != absent.Digest || strings.Contains(deleted.Text, "164") {
		t.Fatalf("deleted memory resurrected: %+v %v", deleted, err)
	}
}

func TestExamMemoryRejectsCorruptionLimitsAndUnsupportedSchema(t *testing.T) {
	cases := map[string]func(ExamMemory) []byte{
		"invalid-version": func(r ExamMemory) []byte { r.Version = 2; b, _ := json.Marshal(r); return b },
		"wrong-link":      func(r ExamMemory) []byte { r.LinkID = "lnk_wrong000000001"; b, _ := json.Marshal(r); return b },
		"invalid-source": func(r ExamMemory) []byte {
			r.SourceNativeSessionID = "source\npretend-cc"
			b, _ := json.Marshal(r)
			return b
		},
		"invalid-model":  func(r ExamMemory) []byte { r.TargetModel = ""; b, _ := json.Marshal(r); return b },
		"too-many-runes": func(r ExamMemory) []byte { r.Memory = strings.Repeat("题", 4001); b, _ := json.Marshal(r); return b },
		"oversized-file": func(ExamMemory) []byte { return []byte(strings.Repeat(" ", maxMemoryFileBytes+1)) },
		"malformed":      func(ExamMemory) []byte { return []byte("{broken") },
		"invalid-utf8":   func(ExamMemory) []byte { return []byte{0xff} },
		"missing-memory": func(r ExamMemory) []byte {
			b, _ := json.Marshal(r)
			return []byte(strings.Replace(string(b), `,"memory":"`+r.Memory+`"`, "", 1))
		},
		"null-memory": func(r ExamMemory) []byte {
			b, _ := json.Marshal(r)
			return []byte(strings.Replace(string(b), `"memory":"`+r.Memory+`"`, `"memory":null`, 1))
		},
		"trailing-json": func(r ExamMemory) []byte { b, _ := json.Marshal(r); return append(b, []byte(` {"version":1}`)...) },
		"unknown-field": func(r ExamMemory) []byte {
			b, _ := json.Marshal(r)
			return []byte(strings.Replace(string(b), `"version":1`, `"version":1,"web_path":"evil"`, 1))
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			binding, record, path := examMemoryFixture(t)
			saveMemoryFixture(t, path, record)
			if err := os.WriteFile(path, mutate(record), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadExamReference(binding)
			if err == nil || got.Present || strings.Contains(got.Text, record.Memory) {
				t.Fatalf("unverified data used: %+v %v", got, err)
			}
		})
	}
}

func TestExamMemoryRejectsNonregularFileAndSymlink(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		binding, _, path := examMemoryFixture(t)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadExamReference(binding); err == nil || got.Present {
			t.Fatalf("directory used as memory: %+v %v", got, err)
		}
	})
	for _, kind := range []string{"file", "parent", "root"} {
		t.Run(kind, func(t *testing.T) {
			binding, record, path := examMemoryFixture(t)
			outside := t.TempDir()
			outsideFile := filepath.Join(outside, "memory.json")
			saveMemoryFixture(t, outsideFile, record)
			var target, link string
			switch kind {
			case "file":
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				target, link = outsideFile, path
			case "parent":
				target, link = outside, filepath.Join(binding.LocalRoot, ".private")
			case "root":
				target, link = binding.LocalRoot, filepath.Join(t.TempDir(), "linked-root")
				binding.LocalRoot = link
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("environment cannot create symlink: %v", err)
			}
			got, err := ReadExamReference(binding)
			if err == nil || got.Present || strings.Contains(got.Text, record.Memory) {
				t.Fatalf("symlink followed: %+v %v", got, err)
			}
		})
	}
}
