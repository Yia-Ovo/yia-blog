package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func bridgeFixture() (*AIDomainService, *do.AIBridgeState, do.AIAccess, time.Time) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	a := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Date(2026, 11, 8, 2, 0, 0, 0, time.UTC)
	st := &do.AIBridgeState{AdminID: 1, Device: do.AIBridgeDevice{ID: "device-00000000001", TokenHash: "hash", TokenVersion: 7}, Threads: map[string]string{"thread-00000000001": "yia-blog"}}
	return s, st, a, now
}

func TestBridgeOwnerVersionAndProjectBoundaries(t *testing.T) {
	s, st, a, now := bridgeFixture()
	for _, bad := range []do.AIAccess{{AdminID: 1}, {AdminID: 2, PrivateKnowledge: true}} {
		if _, e := s.CreateBridgeJob(st, bad, 7, "request-000000001", "thread-00000000001", "问题", now); e == nil {
			t.Fatal("unauthorized owner accepted")
		}
		if _, e := s.ClaimBridgeJob(st, bad, "lease", now); e == nil {
			t.Fatal("unauthorized claim accepted")
		}
	}
	if _, e := s.CreateBridgeJob(st, a, 8, "request-000000001", "thread-00000000001", "问题", now); e == nil {
		t.Fatal("password change did not invalidate device")
	}
	if _, e := s.CreateBridgeJob(st, a, 7, "request-000000001", "other-00000000001", "问题", now); e == nil {
		t.Fatal("unregistered thread accepted")
	}
	if e := s.AuthenticateBridge(st, a, st.Device.ID, "hash", 8); e == nil {
		t.Fatal("old device token accepted")
	}
}

func TestBridgeLostClaimCanRetryButStartedWorkCannotReplay(t *testing.T) {
	s, st, a, now := bridgeFixture()
	j, e := s.CreateBridgeJob(st, a, 7, "request-000000001", "thread-00000000001", "问题", now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateBridgeJob(st, a, 7, j.ID, j.ThreadID, j.Content, now); e != nil || st.Requests != 1 || len(st.Jobs) != 1 {
		t.Fatal("duplicate charged")
	}
	if _, e = s.CreateBridgeJob(st, a, 7, j.ID, j.ThreadID, "不同的问题", now); e == nil {
		t.Fatal("changed duplicate accepted")
	}
	claim, e := s.ClaimBridgeJob(st, a, "first-lease", now)
	if e != nil {
		t.Fatal(e)
	}
	retry, _ := s.ClaimBridgeJob(st, a, "new-lease", now.Add(time.Second))
	if retry.Lease != claim.Lease {
		t.Fatal("lost claim duplicated")
	}
	s.ExpireBridge(st, now.Add(consts.AIBridgeClaimDuration+time.Second))
	if st.Jobs[0].Status != consts.AIBridgeQueued {
		t.Fatal("unstarted job not returned")
	}
	claim, _ = s.ClaimBridgeJob(st, a, "second-lease", now.Add(3*time.Minute))
	if e = s.ReportBridgeJob(st, a, claim.ID, claim.Lease, consts.AIBridgeRunning, "", "", now.Add(3*time.Minute)); e != nil {
		t.Fatal(e)
	}
	if e = s.ReportBridgeJob(st, a, claim.ID, claim.Lease, consts.AIBridgeQueued, "", "", now.Add(4*time.Minute)); e == nil {
		t.Fatal("started job replay enabled")
	}
	s.ExpireBridge(st, now.Add(24*time.Minute))
	if st.Jobs[0].Status != consts.AIBridgeUncertain {
		t.Fatal("started job not marked uncertain")
	}
	if claim, _ = s.ClaimBridgeJob(st, a, "third-lease", now.Add(25*time.Minute)); claim != nil {
		t.Fatal("uncertain job replayed")
	}
}

func TestBridgePairIsOneUseAndRevokesPreviousDevice(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Jobs = []do.AIBridgeJob{{ID: "request-000000001", Status: consts.AIBridgeQueued}}
	if e := s.PairBridge(st, a, "pair-hash", 7, now); e != nil {
		t.Fatal(e)
	}
	if e := s.RegisterBridge(st, a, "wrong", "new-device-000001", "电脑", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 7, now); e == nil {
		t.Fatal("wrong code accepted")
	}
	if e := s.RegisterBridge(st, a, "pair-hash", "new-device-000001", "电脑", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 8, now); e == nil {
		t.Fatal("pairing code survived password change")
	}
	if e := s.RegisterBridge(st, a, "pair-hash", "new-device-000001", "电脑", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 7, now); e != nil {
		t.Fatal(e)
	}
	if len(st.Threads) != 0 || st.Jobs[0].Status != consts.AIBridgeUncertain {
		t.Fatal("previous device retained work")
	}
	if e := s.RegisterBridge(st, a, "pair-hash", "new-device-000002", "电脑", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 7, now); e == nil {
		t.Fatal("code reused")
	}
	if e := s.AuthenticateBridge(st, a, "device-00000000001", "hash", 7); e == nil {
		t.Fatal("old token accepted")
	}
}
