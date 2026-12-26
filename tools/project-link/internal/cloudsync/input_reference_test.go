package cloudsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInputReferenceDigestIncludesUndisplayedLearningRecords(t *testing.T) {
	ws := metadataWorkspace(t)
	now := time.Now().UTC()
	records := []SyncLearningRecord{}
	for _, id := range []string{"a", "b", "c", "d"} {
		records = append(records, SyncLearningRecord{ID: id, Question: "问题", Correction: "订正", UpdatedAt: now})
	}
	if err := saveCurrentMetadata(syncDir(ws), records, "记忆"); err != nil {
		t.Fatal(err)
	}
	first, err := ReadInputReference(ws)
	if err != nil {
		t.Fatal(err)
	}
	records[3].Correction = "未展示记录也已更新"
	if err := saveCurrentMetadata(syncDir(ws), records, "记忆"); err != nil {
		t.Fatal(err)
	}
	second, err := ReadInputReference(ws)
	if err != nil {
		t.Fatal(err)
	}
	if first.Text != second.Text || first.Digest == second.Digest {
		t.Fatal("digest used truncated reference instead of full snapshot")
	}
	if err := saveCurrentMetadata(syncDir(ws), nil, ""); err != nil {
		t.Fatal(err)
	}
	deleted, err := ReadInputReference(ws)
	if err != nil || !strings.Contains(deleted.Text, "当前学习记录：空") || !strings.Contains(deleted.Text, "当前项目记忆：空") {
		t.Fatalf("deletion not authoritative: %+v %v", deleted, err)
	}
}

func TestInputReferenceInvalidCurrentSnapshotDoesNotResurrectHandoff(t *testing.T) {
	ws := metadataWorkspace(t)
	dir := syncDir(ws)
	if err := saveCurrentMetadata(dir, []SyncLearningRecord{{ID: "a", Question: "问题"}}, "当前记忆"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, MemoryCurrentFileName), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, HandoffFileName), []byte("旧记忆"), 0600); err != nil {
		t.Fatal(err)
	}
	reference, err := ReadInputReference(ws)
	if err == nil || reference.Text != "" || reference.Digest != "" {
		t.Fatalf("invalid current data resurrected history: %+v %v", reference, err)
	}
}
