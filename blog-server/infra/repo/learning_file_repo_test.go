package repo

import (
	"blog-server/domain/do"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLearningFileBoundaries(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, ".private", "03-学习笔记")
	if err := os.MkdirAll(filepath.Join(folder, ".source"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"notes.md": []byte("# 面试笔记\nsecret=private-secret-value-123456"), ".hidden.md": []byte("hidden"), "bad.md": {0xff, 0xfe}, "x.env": []byte("credential"), ".source/cache.md": []byte("cached")}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(folder, filepath.FromSlash(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	docs, err := NewLearningFileRepo(root).Documents(context.Background())
	if err != nil || len(docs) != 1 {
		t.Fatalf("file filtering: %+v %v", docs, err)
	}
	if docs[0].Title != "面试笔记" || strings.Contains(docs[0].Content, "private-secret-value") || len(docs[0].ID) != 64 {
		t.Fatal("title or content boundary failed")
	}
	outside := filepath.Join(root, "outside.md")
	os.WriteFile(outside, []byte("outside"), 0600)
	if err := os.Symlink(outside, filepath.Join(folder, "link.md")); err == nil {
		docs, err = NewLearningFileRepo(root).Documents(context.Background())
		if err != nil || len(docs) != 1 {
			t.Fatal("symlink followed")
		}
	}
}

func TestLearningProgressCallbackRollback(t *testing.T) {
	r := NewLearningProgressFileRepo(t.TempDir())
	ctx := context.Background()
	err := r.Update(ctx, 1, func(state *do.LearningState) error {
		state.Positions["test"] = do.LearningPosition{Percent: 90}
		return errors.New("refuse")
	})
	if err == nil {
		t.Fatal("failed callback accepted")
	}
	if err = r.Update(ctx, 1, func(state *do.LearningState) error {
		if len(state.Positions) != 0 {
			t.Fatal("failed callback persisted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
