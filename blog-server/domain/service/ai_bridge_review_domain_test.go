package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"testing"
	"time"
)

func reviewedBridgeFixture(status, executor string) (*AIDomainService, *do.AIBridgeState, do.AIAccess, do.AIBridgeJob, time.Time) {
	s, state, access, now := bridgeFixture()
	job := do.AIBridgeJob{ID: "bridge-review-0001", ThreadID: "thread-00000000001", Content: "original question", Status: status,
		Executor: executor, Lease: "original-lease", TurnID: "original-turn", Message: "original diagnostic", Answer: "original answer",
		CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-30 * time.Minute), LeaseUntil: now.Add(time.Minute),
		Attachments: []do.AIBridgeAttachment{{ID: "review-attachment-01", Name: "original.txt", AdminID: 1, ThreadID: "thread-00000000001", JobID: "bridge-review-0001", MediaType: "text/plain", SHA256: "original-hash", Size: 12, CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}}}
	state.Requests = 3
	state.Jobs = []do.AIBridgeJob{job}
	return s, state, access, job, now
}

func TestReviewBridgeJobMetadataOnlyAndIdempotent(t *testing.T) {
	for _, executor := range []string{"", consts.AIBridgeExecutorDesktop} {
		for _, status := range []string{consts.AIBridgeFailed, consts.AIBridgeUncertain} {
			t.Run(executor+"/"+status, func(t *testing.T) {
				s, state, access, original, now := reviewedBridgeFixture(status, executor)
				job, err := s.ReviewBridgeJob(state, access, original.ID, now)
				if err != nil || job.ReviewedAt == nil || !job.ReviewedAt.Equal(now) {
					t.Fatalf("review metadata missing: %+v %v", job, err)
				}
				withoutReview := *job
				withoutReview.ReviewedAt = nil
				if !reflect.DeepEqual(withoutReview, original) || state.Requests != 3 {
					t.Fatal("review changed original task fields or charge")
				}
				second, err := s.ReviewBridgeJob(state, access, original.ID, now.Add(time.Hour))
				if err != nil || !second.ReviewedAt.Equal(now) || !second.UpdatedAt.Equal(original.UpdatedAt) {
					t.Fatal("repeat review changed timestamps", err)
				}
				if claim, err := s.ClaimBridgeJob(state, access, "new-lease", now); err != nil || claim != nil {
					t.Fatal("review made terminal task executable", claim, err)
				}
				duplicate, err := s.CreateBridgeJob(state, access, 7, original.ID, original.ThreadID, original.Content, now, []string{original.Attachments[0].ID})
				if err != nil || duplicate.Status != status || len(state.Jobs) != 1 || state.Requests != 3 || !duplicate.ReviewedAt.Equal(now) {
					t.Fatal("review enabled duplicate execution or charge", err)
				}
			})
		}
	}
}

func TestReviewBridgeJobRejectsIdentityIDsStatusAndAPI(t *testing.T) {
	for _, fault := range []string{"ordinary-admin", "foreign-access", "foreign-state", "invalid-id", "missing-id", "zero-time", "queued", "claimed", "running", "completed", "unknown-status", "api", "unknown-executor"} {
		t.Run(fault, func(t *testing.T) {
			s, state, access, original, now := reviewedBridgeFixture(consts.AIBridgeFailed, consts.AIBridgeExecutorDesktop)
			id := original.ID
			switch fault {
			case "ordinary-admin":
				access.PrivateKnowledge = false
			case "foreign-access":
				access.AdminID = 2
			case "foreign-state":
				state.AdminID = 2
			case "invalid-id":
				id = "../../other"
			case "missing-id":
				id = "bridge-missing-001"
			case "zero-time":
				now = time.Time{}
			case "api":
				state.Jobs[0].Executor = consts.AIBridgeExecutorAPI
			case "unknown-executor":
				state.Jobs[0].Executor = "other"
			case "unknown-status":
				state.Jobs[0].Status = "other"
			default:
				state.Jobs[0].Status = fault
			}
			before := state.Jobs[0]
			if _, err := s.ReviewBridgeJob(state, access, id, now); err == nil {
				t.Fatal("invalid review accepted")
			}
			if !reflect.DeepEqual(state.Jobs[0], before) || state.Requests != 3 {
				t.Fatal("denied review changed task")
			}
		})
	}
}
