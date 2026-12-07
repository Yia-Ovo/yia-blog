package repo

import (
	"blog-server/domain/do"
	domain "blog-server/domain/service"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSharedConcurrentAppendAndReload(t *testing.T) {
	directory := t.TempDir()
	r := NewAISharedFileRepo(directory)
	s := &domain.AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	var wait sync.WaitGroup
	for i := 0; i < 25; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			err := r.Update(context.Background(), 1, func(record *do.AISharedRecord) error {
				return s.MergeShared(record, access, []do.AISharedMessage{{ID: fmt.Sprintf("codex-message-%06d", i), Source: "codex", Role: "user", Content: fmt.Sprint(i), CreateAt: time.Now().UTC()}}, "", "", true)
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wait.Wait()
	if err := NewAISharedFileRepo(directory).Update(context.Background(), 1, func(record *do.AISharedRecord) error {
		if len(record.Messages) != 25 {
			t.Fatalf("lost concurrent messages: %d", len(record.Messages))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
