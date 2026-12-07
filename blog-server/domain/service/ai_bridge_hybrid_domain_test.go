package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"testing"
	"time"
)

func TestBridgeHybridRoutingStaysWithTheOriginalExecutor(t *testing.T) {
	for _, test := range []struct {
		name     string
		age      time.Duration
		executor string
	}{
		{"online", time.Second, consts.AIBridgeExecutorDesktop},
		{"heartbeat boundary", consts.AIBridgeOnlineDuration, consts.AIBridgeExecutorAPI},
		{"offline", time.Hour, consts.AIBridgeExecutorAPI},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Device.LastSeen = now.Add(-test.age)
			job, created, err := s.CreateRoutedBridgeJob(st, a, 7, "request-000000001", "thread-00000000001", "继续", now)
			if err != nil || !created || job.Executor != test.executor {
				t.Fatalf("job=%+v created=%v err=%v", job, created, err)
			}
			st.Device.LastSeen = now.Add(time.Hour)
			retry, created, err := s.CreateRoutedBridgeJob(st, a, 7, job.ID, job.ThreadID, job.Content, now.Add(time.Second))
			if err != nil || created || retry.Executor != test.executor || st.Requests != 1 || len(st.Jobs) != 1 {
				t.Fatalf("duplicate changed route or charge: %+v %v", retry, err)
			}
			if _, _, err = s.CreateRoutedBridgeJob(st, a, 7, job.ID, job.ThreadID, "不同的问题", now); err == nil {
				t.Fatal("changed duplicate accepted")
			}
		})
	}
}

func TestBridgeHybridBusyOnlineAndStartedDesktopStayOnDesktop(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.LastSeen = now
	st.Jobs = []do.AIBridgeJob{{ID: "request-started-01", ThreadID: "thread-00000000001", Status: consts.AIBridgeRunning, Lease: "lease", LeaseUntil: now.Add(time.Minute)}}
	job, _, err := s.CreateRoutedBridgeJob(st, a, 7, "request-000000002", "thread-00000000001", "下一个问题", now)
	if err != nil || job.Executor != consts.AIBridgeExecutorDesktop {
		t.Fatalf("busy online desktop routed away: %+v %v", job, err)
	}
	st.Device.LastSeen = now.Add(-time.Hour)
	retry, created, err := s.CreateRoutedBridgeJob(st, a, 7, "request-000000002", "thread-00000000001", "下一个问题", now.Add(2*time.Minute))
	if err != nil || created || retry.Executor != consts.AIBridgeExecutorDesktop {
		t.Fatal("desktop request transferred to API")
	}
	s.ExpireBridge(st, now.Add(2*time.Minute))
	if st.Jobs[0].Status != consts.AIBridgeUncertain || st.Jobs[0].Executor != "" {
		t.Fatal("legacy started desktop request was replayed")
	}
}

func TestBridgeHybridAPIRequestsCannotBeClaimedOrReported(t *testing.T) {
	s, st, a, now := bridgeFixture()
	job, _, err := s.CreateRoutedBridgeJob(st, a, 7, "request-000000001", "thread-00000000001", "离线问题", now)
	if err != nil || job.Executor != consts.AIBridgeExecutorAPI {
		t.Fatal("offline job not routed to API")
	}
	if err = s.StartBridgeAPI(st, a, job.ID, now); err != nil {
		t.Fatal(err)
	}
	if claimed, err := s.ClaimBridgeJob(st, a, "desktop-lease", now); err != nil || claimed != nil {
		t.Fatal("API request handed to desktop")
	}
	if err = s.ReportBridgeJob(st, a, job.ID, "desktop-lease", consts.AIBridgeCompleted, "turn", "", now); err == nil {
		t.Fatal("desktop report changed API request")
	}
	s.ExpireBridge(st, now.Add(consts.AILeaseDuration+time.Second))
	if st.Jobs[0].Status != consts.AIBridgeFailed {
		t.Fatal("interrupted API request stayed pending")
	}
	if claimed, _ := s.ClaimBridgeJob(st, a, "desktop-lease", now.Add(time.Hour)); claimed != nil {
		t.Fatal("interrupted API request replayed on desktop")
	}
}

func TestBridgeHybridAPIWaitDoesNotBlockDesktopRecovery(t *testing.T) {
	for _, phase := range []string{consts.AIBridgeRunning, consts.AIBridgeClaimed, consts.AIBridgeQueued} {
		t.Run(phase, func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Jobs = []do.AIBridgeJob{
				{ID: "api-request-00001", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeRunning, LeaseUntil: now.Add(time.Minute)},
				{ID: "pc-request-000001", Status: phase, Lease: "existing-lease", LeaseUntil: now.Add(time.Minute)},
			}
			claim, err := s.ClaimBridgeJob(st, a, "new-lease", now)
			if err != nil {
				t.Fatal(err)
			}
			if phase == consts.AIBridgeQueued {
				if claim != nil {
					t.Fatal("new desktop question started before API context was ready")
				}
				return
			}
			if claim == nil || claim.ID != "pc-request-000001" || claim.Lease != "existing-lease" {
				t.Fatal("API generation blocked recovering the original desktop turn")
			}
		})
	}
}

func TestBridgeHybridSavedResultsAreIdempotentAndBoundToTheirRequest(t *testing.T) {
	for _, status := range []string{consts.AIStatusCompleted, consts.AIStatusFailed} {
		t.Run(status, func(t *testing.T) {
			s, st, a, now := bridgeFixture()
			st.Jobs = []do.AIBridgeJob{{ID: "request-000000001", ThreadID: "thread-00000000001", Content: "问题", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeRunning}}
			conversation := &do.AIConversation{ContextMode: consts.AIContextProject, OriginImportID: "thread-00000000001", Messages: []do.AIMessage{
				{RequestID: "request-000000001", Role: consts.AIRoleUser, Content: "问题"},
				{RequestID: "request-000000001", Role: consts.AIRoleAssistant, Content: "回答", Status: status},
			}}
			conversation.OriginImportID = "other-thread-0001"
			if err := s.ReconcileBridgeAPI(st, a, st.Jobs[0].ID, conversation, now); err == nil {
				t.Fatal("answer from another conversation accepted")
			}
			conversation.OriginImportID = st.Jobs[0].ThreadID
			conversation.Messages[0].Content = "改过的问题"
			if err := s.ReconcileBridgeAPI(st, a, st.Jobs[0].ID, conversation, now); err == nil {
				t.Fatal("answer for different input accepted")
			}
			conversation.Messages[0].Content = "问题"
			if err := s.ReconcileBridgeAPI(st, a, st.Jobs[0].ID, conversation, now); err != nil {
				t.Fatal(err)
			}
			before := st.Jobs[0]
			if err := s.ReconcileBridgeAPI(st, a, st.Jobs[0].ID, conversation, now.Add(time.Hour)); err != nil || !reflect.DeepEqual(before, st.Jobs[0]) {
				t.Fatal("polling rewrote a final result or timestamp")
			}
			history, err := s.BridgeAPIHistory(st, a, st.Jobs[0].ThreadID)
			if err != nil || (status == consts.AIStatusCompleted && len(history) != 1) || (status == consts.AIStatusFailed && len(history) != 0) {
				t.Fatalf("incorrect offline history: %+v %v", history, err)
			}
		})
	}
}

func TestBridgeHybridContextUsesLatestSnapshotAndCompletedOfflineAnswers(t *testing.T) {
	s, st, a, now := bridgeFixture()
	imported := &do.AIImportedThread{AdminID: 1, ID: "thread-00000000001", Title: "算法训练", Workspace: "yia-blog", UpdatedAt: now, Archived: unarchivedImportFlag(), CatalogUpdatedAt: now, Messages: []do.AIMessage{
		{ID: "snapshot-old", Role: consts.AIRoleUser, Content: "较早的电脑消息", CreateAt: now.Add(-3 * time.Minute)},
		{ID: "snapshot-new", Role: consts.AIRoleAssistant, Content: "刚同步的电脑答案", CreateAt: now.Add(-time.Minute)},
	}}
	st.Jobs = []do.AIBridgeJob{
		{ID: "api-finished-001", ThreadID: imported.ID, Content: "离线提问", Answer: "离线答案", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeCompleted, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-90 * time.Second)},
		{ID: "api-failed-00001", ThreadID: imported.ID, Content: "失败提问", Answer: "失败文字", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeFailed},
	}
	job := do.AIBridgeJob{ID: "api-current-0001", ThreadID: imported.ID, Content: "新问题", Executor: consts.AIBridgeExecutorAPI, CreatedAt: now}
	context, err := s.BridgeAPIContext(st, a, imported, job)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, message := range context.Messages {
		got = append(got, message.Content)
	}
	want := []string{"较早的电脑消息", "离线提问", "离线答案", "刚同步的电脑答案", "新问题"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("context=%v", got)
	}
	if _, err := s.BridgeAPIHistory(st, do.AIAccess{AdminID: 2, PrivateKnowledge: true}, ""); err == nil {
		t.Fatal("offline archive crossed owner boundary")
	}
}

func TestBridgeHybridCapacityNeverEvictsSavedAPIAnswers(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.LastSeen = now
	for range consts.AIBridgeMaxJobs {
		st.Jobs = append(st.Jobs, do.AIBridgeJob{Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeCompleted, Answer: "已保存的答案"})
	}
	if _, _, err := s.CreateRoutedBridgeJob(st, a, 7, "request-000000001", "thread-00000000001", "新问题", now); err == nil || len(st.Jobs) != consts.AIBridgeMaxJobs {
		t.Fatal("saved API answers were silently evicted")
	}
}

func TestBridgeHybridMissingOldWebResultDoesNotRewriteOrBlockSavedJob(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Jobs = []do.AIBridgeJob{{ID: "request-000000001", ThreadID: "thread-00000000001", Content: "旧问题", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeFailed, UpdatedAt: now}}
	before := st.Jobs[0]
	current := &do.AIConversation{ContextMode: consts.AIContextProject, OriginImportID: st.Jobs[0].ThreadID, Messages: []do.AIMessage{{RequestID: "new-request-00001", Role: consts.AIRoleUser, Content: "新问题"}}}
	if err := s.ReconcileBridgeAPI(st, a, st.Jobs[0].ID, current, now.Add(time.Hour)); err != nil || !reflect.DeepEqual(before, st.Jobs[0]) {
		t.Fatal("missing old result blocked reading or changed the saved request")
	}
}
