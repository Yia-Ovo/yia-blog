package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type projectLinkTestAdmins struct {
	repo.AdminMysqlRepo
	items map[uint64]*model.AdminModel
}

func (r *projectLinkTestAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	if item, ok := r.items[id]; ok {
		copied := *item
		return &copied, nil
	}
	return nil, nil
}

func setupProjectLinkAppTest(t *testing.T) (*AIProjectLinkAppService, *projectLinkTestAdmins, string, string, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	admins := &projectLinkTestAdmins{items: map[uint64]*model.AdminModel{
		1: {ID: 1, Status: consts.AdminStatusEnabled, Role: consts.AdminRoleSuper, TokenVersion: 3},
		2: {ID: 2, Status: consts.AdminStatusEnabled, Role: consts.AdminRoleNormal, TokenVersion: 1},
	}}
	adminDomain := appAITestAdminDomain(admins)
	aiDomain := domainservice.NewAIDomainService(adminDomain, do.AIAccessPolicy{
		AllowAllAdmins:           true,
		PrivateKnowledgeAdminIDs: []uint64{1},
	}, 50)
	linkDomain := domainservice.NewAIProjectLinkDomainService(aiDomain)

	bridgeDir := t.TempDir()
	linkDir := t.TempDir()
	bridgeRepo := infrarepo.NewAIBridgeFileRepo(bridgeDir)
	linkRepo := infrarepo.NewAIProjectLinkFileRepo(linkDir)

	deviceID := "dev_0000000000000001"
	deviceToken := "1." + deviceID + ".secret_token_value_123456"
	ctx := context.Background()
	if err := bridgeRepo.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Device = do.AIBridgeDevice{
			ID:           deviceID,
			Name:         "dev-pc",
			TokenHash:    projectLinkSHA256(deviceToken),
			TokenVersion: 3,
			CreatedAt:    now.Add(-time.Hour),
			LastSeen:     now.Add(-time.Minute),
		}
		st.Attachments = []do.AIBridgeAttachment{
			{
				ID:        "att_0000000000000001",
				Name:      "spec.txt",
				MediaType: "text/plain",
				AdminID:   1,
				ExpiresAt: now.Add(time.Hour),
			},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	app := NewAIProjectLinkAppService(linkDomain, aiDomain, linkRepo, bridgeRepo, true)
	app.ConfigureClock(func() time.Time { return now })
	return app, admins, deviceToken, filepath.Join(bridgeDir, "admin-1.json"), &now
}

func TestAIProjectLinkAppEndToEndFlowAndReadOnlyBridgeAuth(t *testing.T) {
	app, admins, deviceToken, bridgeStatePath, now := setupProjectLinkAppTest(t)
	ctx := context.Background()

	bridgeBefore, err := os.ReadFile(bridgeStatePath)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 非法设备 Token 与非所有者均被拒绝
	if _, err := app.RegisterLink(ctx, AIProjectLinkRegisterCommand{
		Token:           "1.dev_0000000000000001.wrong_secret",
		ProjectID:       "yia-blog",
		WorkspaceID:     "ws-yia-blog-main",
		WorkspaceLabel:  "yia-blog (main)",
		Engine:          consts.AIProjectLinkEngineCC,
		NativeSessionID: "sess-cc-00000001",
		InstanceID:      "inst_000000000000001",
		Capabilities:    do.ProjectLinkCapabilities{Protocol: consts.AIProjectLinkProtocolStreamJSON},
	}); err == nil {
		t.Fatal("expected invalid device token to be rejected")
	}
	if _, err := app.ListLinks(ctx, AIProjectLinkListCommand{AdminID: 2}); err == nil {
		t.Fatal("expected non-owner admin to be rejected")
	}

	// 2. 合法设备注册并附带附件发送、领取、租约超时转 uncertain、核对 review
	link, err := app.RegisterLink(ctx, AIProjectLinkRegisterCommand{
		Token:           deviceToken,
		ProjectID:       "yia-blog",
		WorkspaceID:     "ws-yia-blog-main",
		WorkspaceLabel:  "yia-blog (main)",
		Engine:          consts.AIProjectLinkEngineCC,
		NativeSessionID: "sess-cc-00000001",
		InstanceID:      "inst_000000000000001",
		Capabilities:    do.ProjectLinkCapabilities{Protocol: consts.AIProjectLinkProtocolStreamJSON, SupportsResume: true},
	})
	if err != nil {
		t.Fatalf("register link failed: %v", err)
	}

	// 不存在的附件必须拒绝
	if _, err := app.SendMobileInput(ctx, AIProjectLinkSendCommand{
		AdminID:       1,
		LinkID:        link.LinkID,
		RequestID:     "req_bad_att_00000001",
		Content:       "with missing att",
		AttachmentIDs: []string{"att_missing_00000001"},
	}); err == nil {
		t.Fatal("expected missing attachment to be rejected")
	}

	// 合法附件发送成功
	in1, err := app.SendMobileInput(ctx, AIProjectLinkSendCommand{
		AdminID:       1,
		LinkID:        link.LinkID,
		RequestID:     "req_app_e2e_00000001",
		Content:       "inspect code",
		AttachmentIDs: []string{"att_0000000000000001"},
	})
	if err != nil || in1.Sequence != 1 {
		t.Fatalf("send mobile input failed: %+v err=%v", in1, err)
	}

	claimed, err := app.ClaimInput(ctx, AIProjectLinkClaimCommand{
		Token:       deviceToken,
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 1,
	})
	if err != nil || claimed == nil || claimed.Lease == "" {
		t.Fatalf("claim failed: %+v err=%v", claimed, err)
	}

	// 推进时间超过 ClaimDuration -> 触发 uncertain，再由所有者 review
	*now = now.Add(consts.AIProjectLinkClaimDuration + time.Second)
	detail, err := app.GetLinkDetail(ctx, AIProjectLinkDetailCommand{AdminID: 1, LinkID: link.LinkID})
	if err != nil || detail.Inputs[0].Status != consts.AIProjectLinkInputUncertain {
		t.Fatalf("expected uncertain after lease expiry: %+v err=%v", detail, err)
	}
	if _, err := app.ReviewUncertainInput(ctx, AIProjectLinkReviewCommand{
		AdminID:   1,
		LinkID:    link.LinkID,
		RequestID: "req_app_e2e_00000001",
	}); err != nil {
		t.Fatalf("review failed: %v", err)
	}

	// 3. 发起接力 + 两段式 ack-stop（waiting_sol -> activated）
	ho, err := app.RequestHandoffToSol(ctx, AIProjectLinkHandoffSolCommand{
		AdminID:       1,
		LinkID:        link.LinkID,
		TriggerReason: consts.AIProjectLinkTriggerUncertainResolved,
	})
	if err != nil || ho.Stage != consts.AIProjectLinkHandoffAwaitingStopAck {
		t.Fatalf("request handoff failed: %+v err=%v", ho, err)
	}
	waitRes, err := app.AckStopHandoff(ctx, AIProjectLinkAckStopCommand{
		Token:      deviceToken,
		HandoffID:  ho.HandoffID,
		InstanceID: "inst_000000000000001",
		SolReady:   false,
	})
	if err != nil || waitRes.Handoff.Stage != consts.AIProjectLinkHandoffWaitingSol || waitRes.Link.SwitchEpoch != 1 {
		t.Fatalf("ack-stop waiting_sol failed: %+v err=%v", waitRes, err)
	}
	actRes, err := app.AckStopHandoff(ctx, AIProjectLinkAckStopCommand{
		Token:       deviceToken,
		HandoffID:   ho.HandoffID,
		InstanceID:  "inst_000000000000001",
		SolReady:    true,
		ToSessionID: "codex-thread-app-001",
	})
	if err != nil || actRes.Handoff.Stage != consts.AIProjectLinkHandoffActivated || actRes.Link.SwitchEpoch != 2 || actRes.Link.Engine != consts.AIProjectLinkEngineSol {
		t.Fatalf("ack-stop activate failed: %+v err=%v", actRes, err)
	}

	// 4. 密码 TokenVersion 变更后设备凭据立即失效
	admins.items[1].TokenVersion = 4
	if _, err := app.Heartbeat(ctx, AIProjectLinkHeartbeatCommand{
		Token:       deviceToken,
		LinkID:      link.LinkID,
		InstanceID:  "inst_000000000000001",
		SwitchEpoch: 2,
		WriterState: consts.AIProjectLinkWriterIdle,
	}); err == nil {
		t.Fatal("expected device auth to fail after admin token_version bumped")
	}

	// 5. 关键红线校验：全流程复用设备鉴权与附件校验后，旧 AIBridgeState 文件字节零变更
	bridgeAfter, err := os.ReadFile(bridgeStatePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bridgeBefore, bridgeAfter) {
		t.Fatalf("AIBridgeState file was mutated by ProjectLink read-only device auth!\nbefore=%s\nafter=%s", string(bridgeBefore), string(bridgeAfter))
	}
}
