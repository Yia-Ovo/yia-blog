package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"testing"
	"time"
)

func TestBridgeCancelMixedStatesPreservesHistoryAndReportsTruth(t *testing.T) {
	s, st, access, now := bridgeFixture()
	original := do.AIBridgeJob{ID: "cancel-request-01", ThreadID: "thread-00000000001", Content: "original question", Status: consts.AIBridgeQueued, Executor: consts.AIBridgeExecutorDesktop, Message: "original diagnostic", Answer: "original answer", Lease: "stale-lease", LeaseUntil: now.Add(time.Minute), CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute), Attachments: []do.AIBridgeAttachment{{ID: "original-file-0001", Name: "original.txt", SHA256: "synthetic-hash", Size: 12}}}
	claimed := original
	claimed.ID = "cancel-claimed-01"
	claimed.Status = consts.AIBridgeClaimed
	claimed.LeaseUntil = now.Add(-time.Hour)
	running := original
	running.ID = "cancel-running-01"
	running.Status = consts.AIBridgeRunning
	done := original
	done.ID = "cancel-finished-1"
	done.Status = consts.AIBridgeCompleted
	foreign := original
	foreign.ID = "cancel-foreign-01"
	foreign.ThreadID = "thread-00000000002"
	st.Jobs = []do.AIBridgeJob{original, claimed, running, done, foreign}
	st.Requests = 4
	result, err := s.CancelBridgeJobs(st, access, original.ThreadID, []string{original.ID, claimed.ID, running.ID, done.ID, foreign.ID, "cancel-missing-01"}, now)
	if err != nil || !reflect.DeepEqual(result.CancelledIDs, []string{original.ID}) || len(result.Jobs) != 4 || len(result.NotCancelled) != 5 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	expectedReasons := []string{"claimed", "running", "not_queued", "not_found", "not_found"}
	for i, reason := range expectedReasons {
		if result.NotCancelled[i].Reason != reason {
			t.Fatal(result.NotCancelled)
		}
	}
	if result.NotCancelled[0].Status != consts.AIBridgeClaimed || st.Jobs[1].Status != consts.AIBridgeClaimed {
		t.Fatal("expired claim was falsely cancelled")
	}
	wanted := original
	wanted.Status = consts.AIBridgeCancelled
	wanted.Lease = ""
	wanted.LeaseUntil = time.Time{}
	wanted.UpdatedAt = now
	if !reflect.DeepEqual(st.Jobs[0], wanted) || !reflect.DeepEqual(st.Jobs[1:], []do.AIBridgeJob{claimed, running, done, foreign}) || st.Requests != 4 {
		t.Fatal("history, attachment, active task or quota changed")
	}
	repeated, err := s.CancelBridgeJobs(st, access, original.ThreadID, []string{original.ID}, now.Add(time.Hour))
	if err != nil || !reflect.DeepEqual(repeated.CancelledIDs, []string{original.ID}) || !reflect.DeepEqual(st.Jobs[0], wanted) {
		t.Fatal("lost response retry changed cancellation", err)
	}
}

func TestBridgeCancelValidatesWholeBatchBeforeChangingAnyJob(t *testing.T) {
	for _, fault := range []string{"nil", "ordinary", "foreign-owner", "foreign-state", "thread", "empty", "duplicate", "invalid-id", "too-many", "zero-time"} {
		t.Run(fault, func(t *testing.T) {
			s, st, access, now := bridgeFixture()
			original := do.AIBridgeJob{ID: "cancel-request-01", ThreadID: "thread-00000000001", Content: "keep original", Status: consts.AIBridgeQueued}
			st.Jobs = []do.AIBridgeJob{original}
			thread := original.ThreadID
			ids := []string{original.ID}
			switch fault {
			case "nil":
				st = nil
			case "ordinary":
				access.PrivateKnowledge = false
			case "foreign-owner":
				access.AdminID = 2
			case "foreign-state":
				st.AdminID = 2
			case "thread":
				thread = "../../other"
			case "empty":
				ids = nil
			case "duplicate":
				ids = append(ids, original.ID)
			case "invalid-id":
				ids = append(ids, "../../other")
			case "too-many":
				for range 20 {
					ids = append(ids, original.ID)
				}
			case "zero-time":
				now = time.Time{}
			}
			if result, err := s.CancelBridgeJobs(st, access, thread, ids, now); err == nil || result != nil {
				t.Fatal("invalid batch accepted")
			}
			if st != nil && !reflect.DeepEqual(st.Jobs, []do.AIBridgeJob{original}) {
				t.Fatal("invalid batch partially modified jobs")
			}
		})
	}
}

func TestBridgeCancelCannotClaimReportRequeueOrReplayAfterReconnect(t *testing.T) {
	s, st, access, now := bridgeFixture()
	job, err := s.CreateBridgeJob(st, access, 7, "cancel-request-01", "thread-00000000001", "original question", now)
	if err != nil {
		t.Fatal(err)
	}
	id, thread, content := job.ID, job.ThreadID, job.Content
	if _, err = s.CancelBridgeJobs(st, access, thread, []string{id}, now); err != nil {
		t.Fatal(err)
	}
	cancelled := st.Jobs[0]
	if claim, err := s.ClaimBridgeJob(st, access, "new-lease", now); err != nil || claim != nil {
		t.Fatal("cancelled job claimed", claim, err)
	}
	if claim, err := s.ClaimBridgeConcurrent(st, access, "concurrent-lease", now, true, nil, nil); err != nil || claim != nil {
		t.Fatal("cancelled job concurrently claimed", claim, err)
	}
	s.ExpireBridge(st, now.Add(48*time.Hour))
	for _, phase := range []string{consts.AIBridgeQueued, consts.AIBridgeRunning, consts.AIBridgeCompleted} {
		if err = s.ReportBridgeJob(st, access, id, "stale-lease", phase, "old-turn", "late response", now); err == nil {
			t.Fatal("cancelled job accepted late report", phase)
		}
	}
	repeated, created, err := s.CreateRoutedBridgeJob(st, access, 7, id, thread, content, now.Add(time.Second))
	if err != nil || created || repeated.Status != consts.AIBridgeCancelled || st.Requests != 1 || !reflect.DeepEqual(st.Jobs[0], cancelled) {
		t.Fatal("cancelled request replayed", err)
	}
}

func TestBridgeCancelAPIReplyDoesNotResurrectCancelledQueue(t *testing.T) {
	s, st, access, now := bridgeFixture()
	id := "cancel-api-job-01"
	thread := "thread-00000000001"
	st.Jobs = []do.AIBridgeJob{{ID: id, ThreadID: thread, Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeQueued, Content: "original", CreatedAt: now}}
	if _, err := s.CancelBridgeJobs(st, access, thread, []string{id}, now); err != nil {
		t.Fatal(err)
	}
	cancelled := st.Jobs[0]
	conversation := &do.AIConversation{ContextMode: consts.AIContextProject, OriginImportID: thread, Messages: []do.AIMessage{{RequestID: id, Role: consts.AIRoleUser, Content: "original"}, {RequestID: id, Role: consts.AIRoleAssistant, Content: "late answer", Status: consts.AIStatusCompleted}}}
	if err := s.ReconcileBridgeAPI(st, access, id, conversation, now.Add(time.Second)); err != nil || !reflect.DeepEqual(st.Jobs[0], cancelled) {
		t.Fatal("late API result changed cancelled job", err)
	}
	if err := s.StartBridgeAPI(st, access, id, now); err == nil {
		t.Fatal("cancelled API task started")
	}
	history, err := s.BridgeAPIHistory(st, access, thread)
	if err != nil || len(history) != 0 {
		t.Fatal("cancelled job became offline completion", history, err)
	}
}
