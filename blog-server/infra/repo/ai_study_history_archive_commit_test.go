package repo

import (
	"blog-server/domain/do"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudyHistoryReadsCommittedOldArchiveButNotUncommittedBlob(t *testing.T) {
	directory := t.TempDir()
	r := NewAIStudyMemoryFileRepo(directory)
	old := "第42题\nA.原选项\nB.最后选项\n原批改_OLD_END"
	saveStudyTest(t, r, "save_request_00000001", 0, old)
	saveStudyTest(t, r, "save_request_00000002", 1, "当前云端完整原档")
	base := filepath.Join(directory, "admin-1", studyStorageName(studyTestKey))
	orphan := "未提交原档_ORPHAN_END"
	digest := sha256.Sum256([]byte(orphan))
	hash := hex.EncodeToString(digest[:])
	if err := os.WriteFile(filepath.Join(base, "blobs", hash+".txt"), []byte(orphan), 0600); err != nil {
		t.Fatal(err)
	}
	archives := []string{}
	_, err := r.WalkStudyHistory(context.Background(), 1, studyTestKey, func(v do.AIStudyHistoryRecord) error {
		if v.Archive != "" {
			archives = append(archives, v.Archive)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(archives, "\n")
	if len(archives) != 2 || !strings.Contains(joined, old) || strings.Contains(joined, orphan) {
		t.Fatal("old confirmed archive lost or orphan exposed as committed")
	}
}
