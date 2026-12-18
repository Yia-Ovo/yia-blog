package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func TestConcurrentBridgeKeepsChatOrderAndCapacity(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Threads["thread-00000000002"] = "yia-blog"
	st.Threads["thread-00000000003"] = "yia-blog"
	st.Jobs = []do.AIBridgeJob{
		{ID: "a-first", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued},
		{ID: "a-next", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued},
		{ID: "b-first", ThreadID: "thread-00000000002", Status: consts.AIBridgeQueued},
		{ID: "c-first", ThreadID: "thread-00000000003", Status: consts.AIBridgeQueued},
	}
	for i := range st.Jobs {
		st.Jobs[i].CreatedAt = now
	}
	first, err := s.ClaimBridgeConcurrent(st, a, "lease-a", now, true, nil, nil)
	if err != nil || first == nil || first.ID != "a-first" {
		t.Fatalf("first=%v err=%v", first, err)
	}
	if err := s.ReportBridgeJob(st, a, first.ID, first.Lease, consts.AIBridgeRunning, "turn-a", "", now); err != nil {
		t.Fatal(err)
	}
	held := []do.AIBridgeHeldJob{{ID: first.ID, Lease: first.Lease}}
	recovered, err := s.ClaimBridgeConcurrent(st, a, "different", now, true, nil, nil)
	if err != nil || recovered.ID != first.ID || recovered.Lease != "lease-a" {
		t.Fatal("lost claim was not recovered")
	}
	second, err := s.ClaimBridgeConcurrent(st, a, "lease-b", now, true, held, nil)
	if err != nil || second == nil || second.ID != "b-first" {
		t.Fatalf("second=%v err=%v", second, err)
	}
	held = append(held, do.AIBridgeHeldJob{ID: second.ID, Lease: second.Lease})
	if next, err := s.ClaimBridgeConcurrent(st, a, "third", now, true, held, nil); err != nil || next != nil {
		t.Fatal("capacity exceeded")
	}
	if st.Jobs[1].Status != consts.AIBridgeQueued {
		t.Fatal("same chat overtaken")
	}
	if err := s.ReportBridgeJob(st, a, first.ID, first.Lease, consts.AIBridgeCompleted, "turn-a", "", now); err != nil {
		t.Fatal(err)
	}
	next, err := s.ClaimBridgeConcurrent(st, a, "next", now, true, held[1:], nil)
	if err != nil || next == nil || next.ID != "a-next" {
		t.Fatal("chat did not continue after completed report")
	}
}

func TestConcurrentBridgeRejectsForgedHeldJobsAndSkipsOnlyOwnChats(t *testing.T) {
	for _, held := range [][]do.AIBridgeHeldJob{{{ID: "missing", Lease: "lease"}}, {{ID: "active", Lease: "wrong"}}, {{ID: "active", Lease: "lease"}, {ID: "active", Lease: "lease"}}} {
		s, st, a, now := bridgeFixture()
		st.Jobs = []do.AIBridgeJob{{ID: "active", ThreadID: "thread-00000000001", Status: consts.AIBridgeRunning, Lease: "lease", LeaseUntil: now.Add(time.Minute)}}
		if job, err := s.ClaimBridgeConcurrent(st, a, "new", now, true, held, nil); err == nil || job != nil {
			t.Fatal("forged or duplicate held job accepted")
		}
	}
	s, st, a, now := bridgeFixture()
	if _, err := s.ClaimBridgeConcurrent(st, a, "new", now, true, nil, []string{"outside"}); err == nil {
		t.Fatal("unknown skipped chat accepted")
	}
}

func TestConcurrentBridgeAPIAttachmentsAndUncertainBlockOnlyTheirChat(t *testing.T) {
	for _, phase := range []string{"api", "api-uncertain", "attachment", "uncertain", "busy"} {
		t.Run(phase, func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Threads["thread-00000000002"] = "yia-blog"
			st.Jobs = []do.AIBridgeJob{{ID: "blocked", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued}, {ID: "later", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued}, {ID: "other", ThreadID: "thread-00000000002", Status: consts.AIBridgeQueued}}
			for i := range st.Jobs {
				st.Jobs[i].CreatedAt = now
			}
			var skip []string
			switch phase {
			case "api":
				st.Jobs[0].Executor = consts.AIBridgeExecutorAPI
				st.Jobs[0].Status = consts.AIBridgeRunning
				st.Jobs[0].LeaseUntil = now.Add(time.Minute)
			case "attachment":
				st.Jobs[0].Attachments = []do.AIBridgeAttachment{{ID: "file"}}
			case "uncertain":
				st.Jobs[0].Status = consts.AIBridgeUncertain
			case "api-uncertain":
				st.Jobs[0].Executor = consts.AIBridgeExecutorAPI
				st.Jobs[0].Status = consts.AIBridgeUncertain
			case "busy":
				skip = []string{"thread-00000000001"}
			}
			job, err := s.ClaimBridgeConcurrent(st, a, "lease", now, false, nil, skip)
			if err != nil || job == nil || job.ID != "other" {
				t.Fatalf("other chat blocked: %v %v", job, err)
			}
		})
	}
}

func TestBridgeAPIStartDoesNotOvertakeItsOwnChat(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Jobs = []do.AIBridgeJob{{ID: "first", ThreadID: "thread-00000000001", Status: consts.AIBridgeRunning}, {ID: "api", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued, Executor: consts.AIBridgeExecutorAPI}}
	if err := s.StartBridgeAPI(st, a, "api", now); err == nil {
		t.Fatal("API overtook running desktop task")
	}
	st.Jobs[1].ThreadID = "thread-00000000002"
	if err := s.StartBridgeAPI(st, a, "api", now); err != nil {
		t.Fatal("unrelated chat blocked", err)
	}
}

func TestConcurrentBridgeQueuedAPIFollowsDesktopInTheSameChat(t *testing.T) {
	for _, apiFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "desktop-first", true: "api-first"}[apiFirst], func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Threads["thread-00000000002"] = "yia-blog"
			desktop := do.AIBridgeJob{ID: "desktop", ThreadID: "thread-00000000001", Status: consts.AIBridgeQueued, CreatedAt: now}
			api := do.AIBridgeJob{ID: "api", ThreadID: desktop.ThreadID, Status: consts.AIBridgeQueued, Executor: consts.AIBridgeExecutorAPI, CreatedAt: now}
			st.Jobs = []do.AIBridgeJob{desktop, api}
			if apiFirst {
				st.Jobs[0], st.Jobs[1] = api, desktop
			}
			st.Jobs = append(st.Jobs, do.AIBridgeJob{ID: "other", ThreadID: "thread-00000000002", Status: consts.AIBridgeQueued, CreatedAt: now})
			job, err := s.ClaimBridgeConcurrent(st, a, "lease", now, true, nil, nil)
			want := "desktop"
			if apiFirst {
				want = "other"
			}
			if err != nil || job == nil || job.ID != want {
				t.Fatalf("claim=%v err=%v want=%s", job, err, want)
			}
			if !apiFirst {
				if err := s.StartBridgeAPI(st, a, api.ID, now); err == nil {
					t.Fatal("API overtook desktop task")
				}
				if err := s.ReportBridgeJob(st, a, job.ID, job.Lease, consts.AIBridgeCompleted, "turn", "", now); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.StartBridgeAPI(st, a, api.ID, now); err != nil {
				t.Fatal("API could not continue after its predecessor", err)
			}
		})
	}
}

func TestConcurrentBridgeDefersRecoveryWithoutLosingLeaseOrCapacity(t *testing.T) {
	for _, status := range []string{consts.AIBridgeClaimed, consts.AIBridgeRunning} {
		t.Run(status, func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Threads["thread-00000000002"] = "yia-blog"
			st.Threads["thread-00000000003"] = "yia-blog"
			st.Jobs = []do.AIBridgeJob{
				{ID: "deferred", ThreadID: "thread-00000000001", Status: status, Lease: "original", LeaseUntil: now.Add(time.Minute), CreatedAt: now},
				{ID: "other", ThreadID: "thread-00000000002", Status: consts.AIBridgeQueued, CreatedAt: now},
				{ID: "third", ThreadID: "thread-00000000003", Status: consts.AIBridgeQueued, CreatedAt: now},
			}
			before := st.Jobs[0]
			skip := []string{before.ThreadID}
			job, err := s.ClaimBridgeConcurrent(st, a, "other-lease", now, true, nil, skip)
			if err != nil || job == nil || job.ID != "other" {
				t.Fatalf("deferred recovery blocked other chat: %v %v", job, err)
			}
			if current := st.Jobs[0]; current.Status != before.Status || current.Lease != before.Lease || !current.LeaseUntil.Equal(before.LeaseUntil) {
				t.Fatal("deferring recovery changed the original lease")
			}
			held := []do.AIBridgeHeldJob{{ID: job.ID, Lease: job.Lease}}
			if next, err := s.ClaimBridgeConcurrent(st, a, "third-lease", now, true, held, skip); err != nil || next != nil {
				t.Fatalf("deferred task no longer counted toward capacity: %v %v", next, err)
			}
			recovered, err := s.ClaimBridgeConcurrent(st, a, "new-lease", now, true, held, nil)
			if err != nil || recovered == nil || recovered.ID != before.ID || recovered.Lease != before.Lease {
				t.Fatalf("original task was not recovered: %v %v", recovered, err)
			}
		})
	}
}
