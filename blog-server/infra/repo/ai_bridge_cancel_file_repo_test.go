package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestAIBridgeCancelPersistsOriginalRecordAcrossRestart(t *testing.T) {
	directory := t.TempDir()
	repository := NewAIBridgeFileRepo(directory)
	ctx := context.Background()
	domain := domainservice.NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now().UTC()
	original := do.AIBridgeJob{ID: "cancel-request-01", ThreadID: "thread-00000000001", Content: "original question", Message: "original diagnostic", Status: consts.AIBridgeQueued, CreatedAt: now, UpdatedAt: now, Attachments: []do.AIBridgeAttachment{{ID: "cancel-file-0001", Name: "original.txt", SHA256: "synthetic-hash", Size: 9}}}
	if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error { state.Jobs = []do.AIBridgeJob{original}; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
		_, err := domain.CancelBridgeJobs(state, access, original.ThreadID, []string{original.ID}, now.Add(time.Second))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reloaded := NewAIBridgeFileRepo(directory)
	if err := reloaded.Read(ctx, 1, func(state *do.AIBridgeState) error {
		wanted := original
		wanted.Status = consts.AIBridgeCancelled
		wanted.UpdatedAt = now.Add(time.Second)
		if !reflect.DeepEqual(state.Jobs, []do.AIBridgeJob{wanted}) {
			t.Fatal("cancelled history lost across reload", state.Jobs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Update(ctx, 1, func(state *do.AIBridgeState) error {
		job, err := domain.ClaimBridgeJob(state, access, "reconnected-device-lease", now.Add(time.Second))
		if job != nil {
			t.Fatal("reconnected device received cancelled job")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAIBridgeCancelAndClaimSerializeTruthfully(t *testing.T) {
	domain := domainservice.NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	ctx := context.Background()
	for range 30 {
		repository := NewAIBridgeFileRepo(t.TempDir())
		now := time.Now().UTC()
		id := "cancel-request-01"
		thread := "thread-00000000001"
		if err := repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
			state.Jobs = []do.AIBridgeJob{{ID: id, ThreadID: thread, Content: "original", Status: consts.AIBridgeQueued, CreatedAt: now, UpdatedAt: now}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		errors := make(chan error, 2)
		var group sync.WaitGroup
		group.Add(2)
		var cancellation *do.AIBridgeCancelResult
		var claimed *do.AIBridgeJob
		go func() {
			defer group.Done()
			<-start
			errors <- repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
				var err error
				cancellation, err = domain.CancelBridgeJobs(state, access, thread, []string{id}, now)
				return err
			})
		}()
		go func() {
			defer group.Done()
			<-start
			errors <- repository.Update(ctx, 1, func(state *do.AIBridgeState) error {
				var err error
				claimed, err = domain.ClaimBridgeJob(state, access, "live-device-lease", now)
				return err
			})
		}()
		close(start)
		group.Wait()
		close(errors)
		for err := range errors {
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := repository.Read(ctx, 1, func(state *do.AIBridgeState) error {
			job := state.Jobs[0]
			if len(cancellation.CancelledIDs) == 1 {
				if claimed != nil || job.Status != consts.AIBridgeCancelled || job.Lease != "" {
					t.Fatal("cancel success raced with executable claim", cancellation, claimed, job)
				}
			} else {
				if claimed == nil || job.Status != consts.AIBridgeClaimed || len(cancellation.NotCancelled) != 1 || cancellation.NotCancelled[0].Reason != "claimed" {
					t.Fatal("claimed task falsely cancelled", cancellation, claimed, job)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
