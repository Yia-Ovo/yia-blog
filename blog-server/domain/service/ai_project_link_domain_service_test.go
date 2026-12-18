package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func newTestProjectLinkDomain() (*AIProjectLinkDomainService, do.AIAccess) {
	ai := NewAIDomainService(nil, do.AIAccessPolicy{
		AllowAllAdmins:           true,
		PrivateKnowledgeAdminIDs: []uint64{1},
	}, 50)
	return NewAIProjectLinkDomainService(ai), do.AIAccess{AdminID: 1, PrivateKnowledge: true}
}

func newTestProjectLinkState(adminID uint64) *do.ProjectLinkState {
	return &do.ProjectLinkState{
		Version:  consts.AIProjectLinkStateVersion,
		AdminID:  adminID,
		Links:    []do.ProjectLink{},
		Inputs:   []do.ProjectLinkInput{},
		Handoffs: []do.ProjectLinkHandoff{},
		Ledgers:  []do.SessionLedger{},
	}
}

func defaultRegisterParams(instanceID, sessionID string) do.ProjectLinkRegisterParams {
	return do.ProjectLinkRegisterParams{
		ProjectID:       "yia-blog",
		WorkspaceID:     "ws-yia-blog-main",
		WorkspaceLabel:  "yia-blog (main)",
		Engine:          consts.AIProjectLinkEngineCC,
		NativeSessionID: sessionID,
		InstanceID:      instanceID,
		Capabilities: do.ProjectLinkCapabilities{
			Protocol:               consts.AIProjectLinkProtocolStreamJSON,
			SupportsResume:         true,
			SupportsInterrupt:      true,
			SupportsAttachments:    true,
			SupportsRemoteApproval: true,
		},
		HistoryAnchor: "turn-0001",
	}
}

func TestProjectLinkDomainAccessWhitelistAndPathRejection(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	// 1. 非资料所有者或跨账号状态拒绝
	foreignState := newTestProjectLinkState(2)
	if _, err := svc.RegisterLink(foreignState, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now); err == nil {
		t.Fatal("expected foreign admin state to be rejected")
	}
	nonOwner := do.AIAccess{AdminID: 1, PrivateKnowledge: false}
	if _, err := svc.RegisterLink(newTestProjectLinkState(1), nonOwner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now); err == nil {
		t.Fatal("expected non-owner without private workspace access to be rejected")
	}

	// 2. 非白名单项目拒绝
	state := newTestProjectLinkState(1)
	badProject := defaultRegisterParams("inst_000000000000001", "sess-cc-00000001")
	badProject.ProjectID = "unknown-repo"
	if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", badProject, now); err == nil {
		t.Fatal("expected unregistered project_id to be rejected")
	}

	// 3. 任何路径形态（Windows 盘符、Unix 路径、相对穿越）在 WorkspaceID / WorkspaceLabel / NativeSessionID / HistoryAnchor 均拒绝
	pathPayloads := []func(*do.ProjectLinkRegisterParams){
		func(p *do.ProjectLinkRegisterParams) { p.WorkspaceID = `D:\develop\yia-blog` },
		func(p *do.ProjectLinkRegisterParams) { p.WorkspaceID = "/home/user/yia-blog" },
		func(p *do.ProjectLinkRegisterParams) { p.WorkspaceID = "ws-../../escape" },
		func(p *do.ProjectLinkRegisterParams) { p.WorkspaceLabel = `D:\develop\yia-blog` },
		func(p *do.ProjectLinkRegisterParams) { p.NativeSessionID = "../secret-session" },
		func(p *do.ProjectLinkRegisterParams) { p.HistoryAnchor = `C:\Users\me\transcript.jsonl` },
	}
	for i, mutate := range pathPayloads {
		p := defaultRegisterParams("inst_000000000000001", "sess-cc-00000001")
		mutate(&p)
		if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", p, now); err == nil {
			t.Fatalf("case %d: expected local path payload to be rejected", i)
		}
	}
}

func TestProjectLinkDomainSingleWriterPerCheckoutAndIdempotentReentry(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	// 首次注册成功
	first, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatalf("register first link failed: %v", err)
	}
	if !first.Enabled || first.SwitchEpoch != 1 || first.LastAcceptedSequence != 0 || !first.AllowSolFallback {
		t.Fatalf("unexpected initial link state: %+v", first)
	}

	// 同 LinkID + 同实例 + 同会话幂等重入（允许更新 label 与能力位，不改变 epoch/sequence）
	reentry := defaultRegisterParams("inst_000000000000001", "sess-cc-00000001")
	reentry.LinkID = first.LinkID
	reentry.WorkspaceLabel = "yia-blog (main-updated)"
	again, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_unused_000000002", reentry, now.Add(5*time.Second))
	if err != nil {
		t.Fatalf("idempotent reentry failed: %v", err)
	}
	if again.LinkID != first.LinkID || again.SwitchEpoch != 1 || again.WorkspaceLabel != "yia-blog (main-updated)" || len(state.Links) != 1 {
		t.Fatalf("idempotent reentry did not preserve single link: %+v len=%d", again, len(state.Links))
	}

	// 约束 C：同 checkout 不同 InstanceID 拒绝
	if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000002", defaultRegisterParams("inst_000000000000002", "sess-cc-00000001"), now.Add(6*time.Second)); err == nil {
		t.Fatal("expected different instance_id on same checkout to be rejected")
	}

	// 约束 C：同 checkout 不同 NativeSessionID 拒绝
	if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000003", defaultRegisterParams("inst_000000000000001", "sess-cc-00000002"), now.Add(7*time.Second)); err == nil {
		t.Fatal("expected different native_session_id on same checkout to be rejected")
	}

	// 不同 WorkspaceID 可独立共存
	otherWS := defaultRegisterParams("inst_000000000000009", "sess-neon-00000009")
	otherWS.WorkspaceID = "ws-yia-blog-wt2"
	otherWS.WorkspaceLabel = "yia-blog (worktree-2)"
	otherWS.Engine = consts.AIProjectLinkEngineNeon
	if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000009", otherWS, now.Add(8*time.Second)); err != nil {
		t.Fatalf("different checkout should be allowed: %v", err)
	}

	// 显式关闭原绑定后保留历史，禁止重开旧 LinkID，但允许同 checkout 注册新绑定
	disabled, err := svc.DisableLinkByAdmin(state, owner, first.LinkID, now.Add(10*time.Second))
	if err != nil || disabled.Enabled || disabled.DisabledAt == nil {
		t.Fatalf("disable failed: %+v err=%v", disabled, err)
	}
	if _, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_unused_000000003", reentry, now.Add(11*time.Second)); err == nil {
		t.Fatal("expected reopening disabled link_id to be rejected")
	}
	replacement, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000010", defaultRegisterParams("inst_000000000000010", "sess-cc-00000010"), now.Add(12*time.Second))
	if err != nil || !replacement.Enabled || replacement.LinkID != "lnk_0000000000000010" {
		t.Fatalf("expected new active link after disabling old one: %+v err=%v", replacement, err)
	}
}

func TestProjectLinkDomainOrderingIdempotencyAndDisablePreservesHistory(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 手机提交 seq=1
	in1, created, err := svc.SendMobileInput(state, owner, link.LinkID, "req_0000000000000001", "first task", nil, now.Add(time.Second))
	if err != nil || !created || in1.Sequence != 1 || in1.Status != consts.AIProjectLinkInputQueued {
		t.Fatalf("unexpected first input: %+v created=%v err=%v", in1, created, err)
	}

	// 同 request_id 同内容幂等返回原记录，不递增 Sequence
	in1Dup, created, err := svc.SendMobileInput(state, owner, link.LinkID, "req_0000000000000001", "first task", nil, now.Add(2*time.Second))
	if err != nil || created || in1Dup.Sequence != 1 || state.Links[0].LastAcceptedSequence != 1 {
		t.Fatalf("idempotent send failed: %+v created=%v err=%v", in1Dup, created, err)
	}

	// 同 request_id 异内容报错
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_0000000000000001", "tampered task", nil, now.Add(3*time.Second)); err == nil {
		t.Fatal("expected request_id conflict with different content to error")
	}

	// 终端镜像进入同一全序 seq=2
	termIn, err := svc.MirrorTerminalInput(state, owner, "dev-000000000001", do.ProjectLinkMirrorInputParams{
		LinkID:      link.LinkID,
		RequestID:   "req_0000000000000002",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Content:     "terminal prompt",
		Status:      consts.AIProjectLinkInputCompleted,
		Answer:      "terminal answer",
	}, now.Add(4*time.Second))
	if err != nil || termIn.Sequence != 2 || termIn.Source != consts.AIProjectLinkSourceTerminal {
		t.Fatalf("mirror terminal input failed: %+v err=%v", termIn, err)
	}

	// 手机再提交 seq=3
	in3, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_0000000000000003", "third task", nil, now.Add(5*time.Second))
	if err != nil || in3.Sequence != 3 {
		t.Fatalf("third input failed: %+v err=%v", in3, err)
	}

	// 严格串行领取：先领 seq=1，完成前再次领取返回 nil（绝不越过 seq=1 领 seq=3）
	claimed1, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_00000000000001", now.Add(6*time.Second))
	if err != nil || claimed1 == nil || claimed1.RequestID != "req_0000000000000001" {
		t.Fatalf("claim 1 failed: %+v err=%v", claimed1, err)
	}
	claimedBlocked, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_00000000000002", now.Add(7*time.Second))
	if err != nil || claimedBlocked != nil {
		t.Fatalf("expected serial claim to block while seq=1 is claimed, got: %+v err=%v", claimedBlocked, err)
	}

	// 完成 seq=1 后才能领 seq=3
	if _, stale, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID:      link.LinkID,
		RequestID:   "req_0000000000000001",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Lease:       "lease_00000000000001",
		Phase:       consts.AIProjectLinkInputCompleted,
		Answer:      "done 1",
	}, now.Add(8*time.Second)); err != nil || stale {
		t.Fatalf("report 1 completed failed: stale=%v err=%v", stale, err)
	}
	claimed3, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_00000000000003", now.Add(9*time.Second))
	if err != nil || claimed3 == nil || claimed3.RequestID != "req_0000000000000003" {
		t.Fatalf("claim 3 failed: %+v err=%v", claimed3, err)
	}

	// 关闭绑定：错误实例拒绝；正确实例关闭后保留全部 3 条历史、拒绝新手机输入
	if _, err := svc.DisableLinkByDevice(state, owner, "dev-000000000001", link.LinkID, "inst_wrong_000000009", now.Add(10*time.Second)); err == nil {
		t.Fatal("expected wrong instance disable to fail")
	}
	disabledAt := now.Add(11 * time.Second)
	disabled, err := svc.DisableLinkByDevice(state, owner, "dev-000000000001", link.LinkID, "inst_000000000000001", disabledAt)
	if err != nil || disabled.Enabled || disabled.DisabledAt == nil || !disabled.DisabledAt.Equal(disabledAt) {
		t.Fatalf("device disable failed: %+v err=%v", disabled, err)
	}
	// 幂等关闭保留原始 DisabledAt
	disabledAgain, err := svc.DisableLinkByAdmin(state, owner, link.LinkID, now.Add(20*time.Second))
	if err != nil || !disabledAgain.DisabledAt.Equal(disabledAt) {
		t.Fatalf("repeat disable changed DisabledAt: %+v err=%v", disabledAgain, err)
	}
	// 关闭后拒绝新手机输入
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_0000000000000004", "after disable", nil, now.Add(21*time.Second)); err == nil {
		t.Fatal("expected send after disable to be rejected")
	}
	// 历史完整保留且按 Sequence 升序
	detail, err := svc.GetLinkDetail(state, owner, link.LinkID, now.Add(22*time.Second))
	if err != nil || len(detail.Inputs) != 3 || detail.Inputs[0].Sequence != 1 || detail.Inputs[1].Sequence != 2 || detail.Inputs[2].Sequence != 3 {
		t.Fatalf("disabled link history not preserved in order: %+v err=%v", detail, err)
	}
}

func TestProjectLinkDomainConstraintALeaseExpiryToUncertainAndReviewUnblocksWithoutReplay(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 测试 claimed 状态超时 -> 直接转 uncertain（绝不回到 queued 重放）
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_claimed_expire_1", "may mutate files", nil, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_expire_0000001", now.Add(2*time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("claim failed: %v", err)
	}

	afterExpiry := now.Add(2*time.Second + consts.AIProjectLinkClaimDuration + time.Second)
	// 心跳触发 Expire，且不得把 WriterState 从 uncertain 洗白回 idle
	hb, err := svc.Heartbeat(state, owner, "dev-000000000001", do.ProjectLinkHeartbeatParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		WriterState: consts.AIProjectLinkWriterIdle,
	}, afterExpiry)
	if err != nil {
		t.Fatalf("heartbeat failed: %v", err)
	}
	if hb.WriterState != consts.AIProjectLinkWriterUncertain {
		t.Fatalf("expected writer_state=uncertain after lease expiry, got %s", hb.WriterState)
	}
	if state.Inputs[0].Status != consts.AIProjectLinkInputUncertain || state.Inputs[0].Lease != "" {
		t.Fatalf("expected claimed input to become uncertain with empty lease, got status=%s lease=%q", state.Inputs[0].Status, state.Inputs[0].Lease)
	}

	// 未核对前：新手机输入与设备领取均被阻塞
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_blocked_00000002", "should block", nil, afterExpiry.Add(time.Second)); err == nil {
		t.Fatal("expected send to be blocked while uncertain input is unreviewed")
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_blocked_000002", afterExpiry.Add(2*time.Second)); err == nil {
		t.Fatal("expected claim to be blocked while uncertain input is unreviewed")
	}

	// 过期后的旧租约上报必须拒绝
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID:      link.LinkID,
		RequestID:   "req_claimed_expire_1",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Lease:       "lease_expire_0000001",
		Phase:       consts.AIProjectLinkInputCompleted,
	}, afterExpiry.Add(3*time.Second)); err == nil {
		t.Fatal("expected expired lease report to fail")
	}

	// 所有者核对 review：仅记录 ReviewedAt、保持 status=uncertain（不重放）、并解除阻塞
	reviewTime := afterExpiry.Add(5 * time.Second)
	reviewed, err := svc.ReviewUncertainInput(state, owner, link.LinkID, "req_claimed_expire_1", reviewTime)
	if err != nil {
		t.Fatalf("review failed: %v", err)
	}
	if reviewed.Status != consts.AIProjectLinkInputUncertain || reviewed.ReviewedAt == nil || !reviewed.ReviewedAt.Equal(reviewTime) {
		t.Fatalf("unexpected reviewed input: %+v", reviewed)
	}
	if state.Links[0].WriterState != consts.AIProjectLinkWriterIdle {
		t.Fatalf("expected writer_state unblocked to idle, got %s", state.Links[0].WriterState)
	}
	// 重复 review 幂等，不修改 ReviewedAt
	reviewedAgain, err := svc.ReviewUncertainInput(state, owner, link.LinkID, "req_claimed_expire_1", reviewTime.Add(time.Minute))
	if err != nil || !reviewedAgain.ReviewedAt.Equal(reviewTime) {
		t.Fatalf("repeat review was not idempotent: %+v err=%v", reviewedAgain, err)
	}
	// 解除阻塞后允许提交新请求，且不会重放旧的 uncertain 请求
	in2, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_after_review_002", "next task", nil, reviewTime.Add(time.Second))
	if err != nil || in2.Sequence != 2 {
		t.Fatalf("send after review failed: %+v err=%v", in2, err)
	}
	claimed2, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_run_0000000002", reviewTime.Add(2*time.Second))
	if err != nil || claimed2 == nil || claimed2.RequestID != "req_after_review_002" {
		t.Fatalf("expected to claim new task without replaying uncertain task, got %+v err=%v", claimed2, err)
	}

	// 测试 running 状态超时同样转入 uncertain
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID:      link.LinkID,
		RequestID:   "req_after_review_002",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Lease:       "lease_run_0000000002",
		Phase:       consts.AIProjectLinkInputRunning,
		TurnID:      "turn-running-2",
	}, reviewTime.Add(3*time.Second)); err != nil {
		t.Fatalf("report running failed: %v", err)
	}
	afterRunExpiry := reviewTime.Add(3*time.Second + consts.AIProjectLinkRunDuration + time.Second)
	detail, err := svc.GetLinkDetail(state, owner, link.LinkID, afterRunExpiry)
	if err != nil {
		t.Fatalf("detail query failed: %v", err)
	}
	if detail.Inputs[1].Status != consts.AIProjectLinkInputUncertain || detail.Link.WriterState != consts.AIProjectLinkWriterUncertain {
		t.Fatalf("expected running expiry to become uncertain: input=%+v link=%+v", detail.Inputs[1], detail.Link)
	}
}

func TestProjectLinkDomainConstraintBHandoffTwoPhaseAndFencingToken(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 准备一条正在执行的 epoch=1 输入（用于稍后验证 Fencing Token 拦截迟到回执）以及一条 queued 输入
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_inflight_ep1_001", "running before handoff", nil, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_queued_ep1_00002", "queued before handoff", nil, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	claimed, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_ep1_0000000001", now.Add(3*time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("claim failed: %v", err)
	}
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID:      link.LinkID,
		RequestID:   "req_inflight_ep1_001",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Lease:       "lease_ep1_0000000001",
		Phase:       consts.AIProjectLinkInputRunning,
		TurnID:      "turn-ep1-1",
	}, now.Add(4*time.Second)); err != nil {
		t.Fatalf("report running failed: %v", err)
	}

	// 上传一份 SessionLedger（测试单调序号与冻结引用）
	ledger, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000001",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        1,
		GitHead:          "abc1234567890",
		GitBranch:        "main",
		GitStatusSummary: "M blog-server/domain/do/ai_project_link.go",
		TranscriptAnchor: "line:128",
	}, now.Add(5*time.Second))
	if err != nil || ledger.ContentSHA256 == "" {
		t.Fatalf("upload ledger failed: %+v err=%v", ledger, err)
	}

	// 约束 B：发起 handoff/sol 必须进入 awaiting_stop_ack，绝不跳过停写确认，SwitchEpoch 保持 1
	ho, err := svc.RequestHandoffToSol(state, owner, "ho_00000000000000001", do.ProjectLinkHandoffRequestParams{
		LinkID:        link.LinkID,
		TriggerReason: consts.AIProjectLinkTriggerEngineUnavailable,
	}, now.Add(6*time.Second))
	if err != nil {
		t.Fatalf("request handoff failed: %v", err)
	}
	if ho.Stage != consts.AIProjectLinkHandoffAwaitingStopAck || ho.StopConfirmedAt != nil || state.Links[0].SwitchEpoch != 1 || state.Links[0].WriterState != consts.AIProjectLinkWriterStopping {
		t.Fatalf("unexpected handoff after request: ho=%+v link=%+v", ho, state.Links[0])
	}

	// 约束 B 两段式激活阶段 1：停写确认但 Sol 暂不可用（sol_ready=false）-> waiting_sol，WriterState=offline，SwitchEpoch 不变
	hoWait, linkWait, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:  ho.HandoffID,
		InstanceID: "inst_000000000000001",
		LedgerID:   ledger.LedgerID,
		SolReady:   false,
	}, now.Add(7*time.Second))
	if err != nil {
		t.Fatalf("ack-stop waiting_sol failed: %v", err)
	}
	if hoWait.Stage != consts.AIProjectLinkHandoffWaitingSol || hoWait.StopConfirmedAt == nil || hoWait.LedgerDigest != ledger.ContentSHA256 {
		t.Fatalf("unexpected waiting_sol handoff: %+v", hoWait)
	}
	if linkWait.SwitchEpoch != 1 || linkWait.Engine != consts.AIProjectLinkEngineCC || linkWait.WriterState != consts.AIProjectLinkWriterOffline {
		t.Fatalf("waiting_sol must not advance epoch or switch engine: %+v", linkWait)
	}

	// 约束 B 两段式激活阶段 2：Sol 恢复，传入 sol_ready=true + 合法 to_session_id -> activated，SwitchEpoch=2，Engine=sol
	hoAct, linkAct, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:   ho.HandoffID,
		InstanceID:  "inst_000000000000001",
		LedgerID:    ledger.LedgerID,
		SolReady:    true,
		ToSessionID: "codex-thread-000001",
	}, now.Add(8*time.Second))
	if err != nil {
		t.Fatalf("ack-stop activate failed: %v", err)
	}
	if hoAct.Stage != consts.AIProjectLinkHandoffActivated || hoAct.ToEpoch != 2 || hoAct.ToSessionID != "codex-thread-000001" {
		t.Fatalf("unexpected activated handoff: %+v", hoAct)
	}
	if linkAct.SwitchEpoch != 2 || linkAct.Engine != consts.AIProjectLinkEngineSol || linkAct.NativeSessionID != "codex-thread-000001" || linkAct.WriterState != consts.AIProjectLinkWriterIdle {
		t.Fatalf("unexpected link after activation: %+v", linkAct)
	}
	// 旧 epoch=1 未开始的 queued 输入应已取消，避免死锁新队列
	if state.Inputs[1].Status != consts.AIProjectLinkInputCancelled {
		t.Fatalf("expected unstarted old-epoch queued input cancelled, got %s", state.Inputs[1].Status)
	}
	// 重复 ack-stop 幂等成功
	if _, _, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:   ho.HandoffID,
		InstanceID:  "inst_000000000000001",
		LedgerID:    ledger.LedgerID,
		SolReady:    true,
		ToSessionID: "codex-thread-000001",
	}, now.Add(9*time.Second)); err != nil {
		t.Fatalf("idempotent repeat ack-stop failed: %v", err)
	}

	// Fencing Token 校验：旧 epoch=1 的迟到回执归档为 stale_archived，绝不改写当前 epoch=2 的写者状态
	staleInput, staleArchived, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID:      link.LinkID,
		RequestID:   "req_inflight_ep1_001",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Lease:       "lease_ep1_0000000001",
		Phase:       consts.AIProjectLinkInputCompleted,
		Answer:      "late answer from old engine",
	}, now.Add(10*time.Second))
	if err != nil || !staleArchived || staleInput.Status != consts.AIProjectLinkInputStaleArchived {
		t.Fatalf("expected stale_archived for late old-epoch report, got input=%+v stale=%v err=%v", staleInput, staleArchived, err)
	}
	if state.Links[0].SwitchEpoch != 2 || state.Links[0].Engine != consts.AIProjectLinkEngineSol || state.Links[0].WriterState != consts.AIProjectLinkWriterIdle {
		t.Fatalf("late old-epoch report mutated current writer: %+v", state.Links[0])
	}

	// 旧 epoch=1 的心跳与领取均拒绝
	if _, err := svc.Heartbeat(state, owner, "dev-000000000001", do.ProjectLinkHeartbeatParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		WriterState: consts.AIProjectLinkWriterRunning,
	}, now.Add(11*time.Second)); err == nil {
		t.Fatal("expected stale epoch heartbeat to be rejected")
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_stale_00000001", now.Add(12*time.Second)); err == nil {
		t.Fatal("expected stale epoch claim to be rejected")
	}
}

func TestProjectLinkDomainHandoffIdleStillRequiresAckStopAndUncertainBlocksActivation(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-neon-000001"), now)
	if err != nil {
		t.Fatal(err)
	}
	// 1. 即使原 WriterState == idle，发起 handoff/sol 仍必须进入 awaiting_stop_ack
	if link.WriterState != consts.AIProjectLinkWriterIdle {
		t.Fatalf("expected idle writer_state, got %s", link.WriterState)
	}

	// 制造一条未核对的 uncertain 输入
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_uncertain_ho_001", "uncertain op", nil, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	}, "lease_unc_0000000001", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	afterExpiry := now.Add(2*time.Second + consts.AIProjectLinkClaimDuration + time.Second)
	ho, err := svc.RequestHandoffToSol(state, owner, "ho_uncertain_0000001", do.ProjectLinkHandoffRequestParams{
		LinkID:        link.LinkID,
		TriggerReason: consts.AIProjectLinkTriggerUserManual,
	}, afterExpiry)
	if err != nil {
		t.Fatalf("request handoff failed: %v", err)
	}
	if ho.Stage != consts.AIProjectLinkHandoffAwaitingStopAck || ho.UncertainInputID != "req_uncertain_ho_001" {
		t.Fatalf("expected awaiting_stop_ack with recorded uncertain_input_id, got %+v", ho)
	}

	// 未核对前允许停写进入 waiting_sol，但禁止直接 sol_ready=true 激活 Sol
	if _, _, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:   ho.HandoffID,
		InstanceID:  "inst_000000000000001",
		SolReady:    true,
		ToSessionID: "codex-thread-000009",
	}, afterExpiry.Add(time.Second)); err == nil {
		t.Fatal("expected activation to be blocked while uncertain input is unreviewed")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != 409 {
		t.Fatalf("expected 409 errno, got %v", err)
	}

	// 先确认停写进入 waiting_sol，再 review 核对，随后 sol_ready=true 激活成功
	if _, _, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:  ho.HandoffID,
		InstanceID: "inst_000000000000001",
		SolReady:   false,
	}, afterExpiry.Add(2*time.Second)); err != nil {
		t.Fatalf("ack-stop waiting_sol should succeed before review: %v", err)
	}
	if _, err := svc.ReviewUncertainInput(state, owner, link.LinkID, "req_uncertain_ho_001", afterExpiry.Add(3*time.Second)); err != nil {
		t.Fatalf("review failed: %v", err)
	}
	hoAct, linkAct, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID:   ho.HandoffID,
		InstanceID:  "inst_000000000000001",
		SolReady:    true,
		ToSessionID: "codex-thread-000009",
	}, afterExpiry.Add(4*time.Second))
	if err != nil || hoAct.Stage != consts.AIProjectLinkHandoffActivated || linkAct.SwitchEpoch != 2 {
		t.Fatalf("expected activation after review, got ho=%+v link=%+v err=%v", hoAct, linkAct, err)
	}
}

func TestProjectLinkDomainLedgerMonotonicityBudgetAndPathRejection(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 拒绝 transcript_anchor 暴露本地文件路径
	if _, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000001",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        1,
		TranscriptAnchor: `C:\Users\me\.claude\projects\transcript.jsonl`,
	}, now.Add(time.Second)); err == nil {
		t.Fatal("expected local transcript path in anchor to be rejected")
	}

	// 合法上传 seq=1
	first, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000001",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        1,
		TranscriptAnchor: "line:42",
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("upload ledger 1 failed: %v", err)
	}

	// seq 不单调递增拒绝
	if _, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:        "ldg_0000000000000002",
		LinkID:          link.LinkID,
		Engine:          consts.AIProjectLinkEngineCC,
		NativeSessionID: "sess-cc-00000001",
		SwitchEpoch:     1,
		LedgerSeq:       1,
	}, now.Add(3*time.Second)); err == nil {
		t.Fatal("expected non-monotonic ledger_seq to be rejected")
	}

	// 超大摘要预算拒绝
	if _, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000003",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        2,
		GitStatusSummary: strings.Repeat("a", 5000),
	}, now.Add(4*time.Second)); err == nil {
		t.Fatal("expected oversized ledger summary to be rejected")
	}

	// seq=2 成功并成为 GetLinkDetail 的 LatestLedger
	second, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000004",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        2,
		TranscriptAnchor: "line:99",
	}, now.Add(5*time.Second))
	if err != nil || second.ContentSHA256 == first.ContentSHA256 {
		t.Fatalf("upload ledger 2 failed: %+v err=%v", second, err)
	}

	// 伪造的 64 位 hex ContentSHA256 必须拒绝（common.ParamErr）
	if _, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", do.SessionLedger{
		LedgerID:         "ldg_0000000000000005",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        3,
		CapturedAt:       now.Add(6 * time.Second),
		TranscriptAnchor: "line:120",
		ContentSHA256:    strings.Repeat("a", 64),
	}, now.Add(6*time.Second)); err == nil {
		t.Fatal("expected forged content_sha256 to be rejected")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != common.ParamErr.Code {
		t.Fatalf("expected ParamErr for forged digest, got %v", err)
	}

	// 与规范计算摘要一致的显式 ContentSHA256 放行
	thirdPayload := do.SessionLedger{
		LedgerID:         "ldg_0000000000000006",
		LinkID:           link.LinkID,
		Engine:           consts.AIProjectLinkEngineCC,
		NativeSessionID:  "sess-cc-00000001",
		SwitchEpoch:      1,
		LedgerSeq:        3,
		CapturedAt:       now.Add(7 * time.Second),
		TranscriptAnchor: "line:140",
	}
	expectedDigest, err := do.SessionLedgerDigest(thirdPayload)
	if err != nil {
		t.Fatal(err)
	}
	thirdPayload.ContentSHA256 = expectedDigest
	third, err := svc.UploadLedger(state, owner, "dev-000000000001", "inst_000000000000001", thirdPayload, now.Add(7*time.Second))
	if err != nil || third.ContentSHA256 != expectedDigest {
		t.Fatalf("expected matching explicit content_sha256 to pass: %+v err=%v", third, err)
	}

	detail, err := svc.GetLinkDetail(state, owner, link.LinkID, now.Add(8*time.Second))
	if err != nil || detail.LatestLedger == nil || detail.LatestLedger.LedgerID != third.LedgerID {
		t.Fatalf("expected latest ledger to be seq=3: %+v err=%v", detail, err)
	}
}

func TestProjectLinkDomainMirrorTerminalRunningSurvivesExpireAndCompletes(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 终端发起 running 镜像：必须写入 LeaseUntil 且同步 WriterState=running
	t0 := now.Add(time.Second)
	runningIn, err := svc.MirrorTerminalInput(state, owner, "dev-000000000001", do.ProjectLinkMirrorInputParams{
		LinkID:      link.LinkID,
		RequestID:   "req_term_run_0000001",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Content:     "run local build",
		Status:      consts.AIProjectLinkInputRunning,
		TurnID:      "term-turn-1",
	}, t0)
	if err != nil || runningIn.Status != consts.AIProjectLinkInputRunning || !runningIn.LeaseUntil.Equal(t0.Add(consts.AIProjectLinkRunDuration)) {
		t.Fatalf("expected running terminal input with LeaseUntil, got %+v err=%v", runningIn, err)
	}
	if state.Links[0].WriterState != consts.AIProjectLinkWriterRunning {
		t.Fatalf("expected writer_state=running, got %s", state.Links[0].WriterState)
	}

	// 2. 期间经历 Heartbeat 与 ListLinks（均触发 Expire），绝不可错杀为 uncertain
	hb, err := svc.Heartbeat(state, owner, "dev-000000000001", do.ProjectLinkHeartbeatParams{
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		WriterState: consts.AIProjectLinkWriterRunning,
	}, t0.Add(5*time.Second))
	if err != nil || hb.WriterState != consts.AIProjectLinkWriterRunning {
		t.Fatalf("heartbeat after running mirror failed or turned uncertain: %+v err=%v", hb, err)
	}
	if _, err := svc.ListLinks(state, owner, t0.Add(10*time.Second)); err != nil {
		t.Fatalf("list links failed: %v", err)
	}
	if state.Inputs[0].Status != consts.AIProjectLinkInputRunning {
		t.Fatalf("expected terminal running input not expired early, got %s", state.Inputs[0].Status)
	}

	// 3. 推进到 completed：记录答案、清空 LeaseUntil，且恢复 WriterState=idle
	doneIn, err := svc.MirrorTerminalInput(state, owner, "dev-000000000001", do.ProjectLinkMirrorInputParams{
		LinkID:      link.LinkID,
		RequestID:   "req_term_run_0000001",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Content:     "run local build",
		Status:      consts.AIProjectLinkInputCompleted,
		TurnID:      "term-turn-1",
		Answer:      "build ok",
	}, t0.Add(15*time.Second))
	if err != nil || doneIn.Status != consts.AIProjectLinkInputCompleted || doneIn.Answer != "build ok" || !doneIn.LeaseUntil.IsZero() {
		t.Fatalf("expected completed terminal input with zero LeaseUntil, got %+v err=%v", doneIn, err)
	}
	if state.Links[0].WriterState != consts.AIProjectLinkWriterIdle {
		t.Fatalf("expected writer_state restored to idle, got %s", state.Links[0].WriterState)
	}

	// 4. 若终端 running 真正超过 AIProjectLinkRunDuration 仍未结束，Expire 仍按约束 A 转 uncertain
	t2 := t0.Add(20 * time.Second)
	if _, err := svc.MirrorTerminalInput(state, owner, "dev-000000000001", do.ProjectLinkMirrorInputParams{
		LinkID:      link.LinkID,
		RequestID:   "req_term_run_expire2",
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
		Content:     "hung terminal turn",
		Status:      consts.AIProjectLinkInputRunning,
	}, t2); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListLinks(state, owner, t2.Add(consts.AIProjectLinkRunDuration+time.Second)); err != nil {
		t.Fatal(err)
	}
	if state.Inputs[1].Status != consts.AIProjectLinkInputUncertain || state.Links[0].WriterState != consts.AIProjectLinkWriterUncertain {
		t.Fatalf("expected genuinely expired terminal running input to become uncertain: input=%+v link=%+v", state.Inputs[1], state.Links[0])
	}
}

func TestProjectLinkDomainReportStaleEpochGuardsTerminalAndIdempotent(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}

	// 准备 epoch=1 的 completed、failed、running 与 queued（接力时自动变为 cancelled）四类历史记录
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_ep1_done_0000001", "done prompt", nil, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{LinkID: link.LinkID, InstanceID: "inst_000000000000001", SwitchEpoch: 1}, "lease_done_000000001", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_done_0000001", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_done_000000001", Phase: consts.AIProjectLinkInputCompleted, Answer: "orig answer",
	}, now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_ep1_fail_0000002", "fail prompt", nil, now.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{LinkID: link.LinkID, InstanceID: "inst_000000000000001", SwitchEpoch: 1}, "lease_fail_000000002", now.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_fail_0000002", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_fail_000000002", Phase: consts.AIProjectLinkInputFailed, Message: "orig failure",
	}, now.Add(6*time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_ep1_run_00000003", "inflight prompt", nil, now.Add(7*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_ep1_cancel_00004", "queued prompt", nil, now.Add(8*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{LinkID: link.LinkID, InstanceID: "inst_000000000000001", SwitchEpoch: 1}, "lease_run_0000000003", now.Add(9*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_run_00000003", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_run_0000000003", Phase: consts.AIProjectLinkInputRunning,
	}, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}

	// 切换至 Sol（SwitchEpoch=2）并在新 epoch 提交一条新输入
	ho, err := svc.RequestHandoffToSol(state, owner, "ho_guard_00000000001", do.ProjectLinkHandoffRequestParams{
		LinkID: link.LinkID, TriggerReason: consts.AIProjectLinkTriggerUserManual,
	}, now.Add(11*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.AckStopHandoff(state, owner, "dev-000000000001", do.ProjectLinkAckStopParams{
		HandoffID: ho.HandoffID, InstanceID: "inst_000000000000001", SolReady: true, ToSessionID: "codex-thread-guard-1",
	}, now.Add(12*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_ep2_curr_0000005", "sol prompt", nil, now.Add(13*time.Second)); err != nil {
		t.Fatal(err)
	}

	// 情况 1：已处于 completed / failed / cancelled 的历史输入禁止被旧 epoch 回执篡改
	for _, tc := range []struct {
		reqID      string
		wantStatus string
		wantAnswer string
		wantMsg    string
	}{
		{"req_ep1_done_0000001", consts.AIProjectLinkInputCompleted, "orig answer", ""},
		{"req_ep1_fail_0000002", consts.AIProjectLinkInputFailed, "", "orig failure"},
		{"req_ep1_cancel_00004", consts.AIProjectLinkInputCancelled, "", "执行器已切换至 Sol，旧队列未执行输入已取消。"},
	} {
		if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
			LinkID: link.LinkID, RequestID: tc.reqID, InstanceID: "inst_000000000000001",
			SwitchEpoch: 1, Lease: "any_fake_lease_00001", Phase: consts.AIProjectLinkInputCompleted,
			Answer: "tampered answer", Message: "tampered msg",
		}, now.Add(14*time.Second)); err == nil {
			t.Fatalf("expected terminal input %s (%s) to reject stale report", tc.reqID, tc.wantStatus)
		}
		idx := findInputIndex(state, link.LinkID, tc.reqID)
		if state.Inputs[idx].Status != tc.wantStatus || state.Inputs[idx].Answer != tc.wantAnswer || state.Inputs[idx].Message != tc.wantMsg {
			t.Fatalf("terminal input %s was mutated: %+v", tc.reqID, state.Inputs[idx])
		}
	}

	// 额外防护：旧 epoch=1 回执绝不允许越界触碰当前 epoch=2 的输入
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep2_curr_0000005", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "fake_lease_ep2_00001", Phase: consts.AIProjectLinkInputCompleted, Answer: "hijacked",
	}, now.Add(15*time.Second)); err == nil {
		t.Fatal("expected epoch=1 report targeting epoch=2 input to be rejected")
	}
	if idx := findInputIndex(state, link.LinkID, "req_ep2_curr_0000005"); state.Inputs[idx].Status != consts.AIProjectLinkInputQueued || state.Inputs[idx].Answer != "" {
		t.Fatalf("epoch=2 input was mutated by epoch=1 report: %+v", state.Inputs[idx])
	}

	// 情况 2：旧 epoch 未结 running 输入，错误租约拒绝；正确租约归档为 stale_archived
	if _, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_run_00000003", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "wrong_lease_00000003", Phase: consts.AIProjectLinkInputCompleted, Answer: "bad",
	}, now.Add(16*time.Second)); err == nil {
		t.Fatal("expected wrong lease on stale inflight report to fail")
	}
	archived, stale, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_run_00000003", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_run_0000000003", Phase: consts.AIProjectLinkInputCompleted,
		Answer: "first stale answer", Message: "first stale msg",
	}, now.Add(17*time.Second))
	if err != nil || !stale || archived.Status != consts.AIProjectLinkInputStaleArchived || archived.Lease != "" || !archived.LeaseUntil.IsZero() {
		t.Fatalf("expected stale_archived with cleared lease, got %+v stale=%v err=%v", archived, stale, err)
	}

	// 情况 3：已是 stale_archived 时重复上报幂等返回，绝不覆写原 Answer/Message
	repeat, staleAgain, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_ep1_run_00000003", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_run_0000000003", Phase: consts.AIProjectLinkInputCompleted,
		Answer: "second overwrite attempt", Message: "second msg attempt",
	}, now.Add(18*time.Second))
	if err != nil || !staleAgain || repeat.Status != consts.AIProjectLinkInputStaleArchived || repeat.Answer != "first stale answer" || repeat.Message != "first stale msg" {
		t.Fatalf("repeat stale_archived report was not idempotent or overwrote content: %+v stale=%v err=%v", repeat, staleAgain, err)
	}
}

func TestProjectLinkDomainReportRunningRefreshesLeaseAndVerifyAttachments(t *testing.T) {
	svc, owner := newTestProjectLinkDomain()
	state := newTestProjectLinkState(1)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	// 1. 验证下沉到 Domain 的 VerifyBridgeAttachments 规则
	bridgeState := &do.AIBridgeState{
		AdminID: 1,
		Attachments: []do.AIBridgeAttachment{
			{ID: "att_valid_0000000001", AdminID: 1, ExpiresAt: now.Add(time.Hour)},
			{ID: "att_expired_00000002", AdminID: 1, ExpiresAt: now.Add(-time.Second)},
			{ID: "att_foreign_00000003", AdminID: 2, ExpiresAt: now.Add(time.Hour)},
		},
	}
	if err := svc.VerifyBridgeAttachments(bridgeState, owner, []string{"att_valid_0000000001"}, now); err != nil {
		t.Fatalf("expected valid attachment to pass: %v", err)
	}
	for _, bad := range [][]string{
		{"att_expired_00000002"},
		{"att_foreign_00000003"},
		{"att_missing_00000004"},
		{"att_valid_0000000001", "att_valid_0000000001"},
	} {
		if err := svc.VerifyBridgeAttachments(bridgeState, owner, bad, now); err == nil {
			t.Fatalf("expected invalid attachment list %v to be rejected", bad)
		}
	}
	if err := svc.VerifyBridgeAttachments(&do.AIBridgeState{AdminID: 2}, owner, []string{"att_valid_0000000001"}, now); err == nil {
		t.Fatal("expected foreign bridge state to be rejected")
	}

	// 2. 验证 ReportInput(running -> running) 续租刷新 LeaseUntil
	link, err := svc.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SendMobileInput(state, owner, link.LinkID, "req_long_run_0000001", "long task", nil, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimInput(state, owner, "dev-000000000001", do.ProjectLinkClaimParams{LinkID: link.LinkID, InstanceID: "inst_000000000000001", SwitchEpoch: 1}, "lease_long_000000001", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	tStart := now.Add(3 * time.Second)
	inRun1, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_long_run_0000001", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_long_000000001", Phase: consts.AIProjectLinkInputRunning, Message: "step 1",
	}, tStart)
	if err != nil || !inRun1.LeaseUntil.Equal(tStart.Add(consts.AIProjectLinkRunDuration)) {
		t.Fatalf("expected initial running LeaseUntil: %+v err=%v", inRun1, err)
	}
	// 15 分钟后续报 running -> LeaseUntil 刷新至 tStart + 15m + RunDuration
	tRenew := tStart.Add(15 * time.Minute)
	inRun2, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_long_run_0000001", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_long_000000001", Phase: consts.AIProjectLinkInputRunning, Message: "step 2",
	}, tRenew)
	if err != nil || !inRun2.LeaseUntil.Equal(tRenew.Add(consts.AIProjectLinkRunDuration)) {
		t.Fatalf("expected renewed LeaseUntil after running->running: %+v err=%v", inRun2, err)
	}
	// 超过首次租约（25 分钟）但仍在续租期内：不会转 uncertain，且可正常 completed
	tComplete := tStart.Add(25 * time.Minute)
	if _, err := svc.ListLinks(state, owner, tComplete); err != nil {
		t.Fatal(err)
	}
	if state.Inputs[0].Status != consts.AIProjectLinkInputRunning {
		t.Fatalf("expected renewed running task to survive original deadline, got %s", state.Inputs[0].Status)
	}
	done, _, err := svc.ReportInput(state, owner, "dev-000000000001", do.ProjectLinkReportParams{
		LinkID: link.LinkID, RequestID: "req_long_run_0000001", InstanceID: "inst_000000000000001",
		SwitchEpoch: 1, Lease: "lease_long_000000001", Phase: consts.AIProjectLinkInputCompleted, Answer: "finished",
	}, tComplete.Add(time.Second))
	if err != nil || done.Status != consts.AIProjectLinkInputCompleted || !done.LeaseUntil.IsZero() {
		t.Fatalf("expected completion after renewal: %+v err=%v", done, err)
	}
}
