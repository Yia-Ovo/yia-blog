package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func realtimeDomainFixture(t *testing.T) (*AIProjectLinkDomainService, do.AIAccess, *do.ProjectLinkState, *do.ProjectLinkRealtimeState, do.ProjectLinkRealtimeEvent, time.Time) {
	t.Helper()
	s, owner := newTestProjectLinkDomain()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	state := newTestProjectLinkState(owner.AdminID)
	link, err := s.RegisterLink(state, owner, "dev-000000000001", "lnk_0000000000000001", defaultRegisterParams("inst_000000000000001", "sess-cc-00000001"), now)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := s.ValidateRealtimeBinding(state, owner, link.DeviceID, link.LinkID, link.InstanceID, link.SwitchEpoch)
	if err != nil {
		t.Fatal(err)
	}
	realtime := &do.ProjectLinkRealtimeState{Binding: binding, Approvals: []do.ProjectLinkApproval{}}
	event := do.ProjectLinkRealtimeEvent{Type: "approval_request", LinkID: link.LinkID, SwitchEpoch: link.SwitchEpoch, TS: now, RequestID: "req_0000000000000001", ApprovalID: "apr_0000000000000001", ToolName: "read_file", ToolSummary: "读取项目说明的受控片段", ExpiresAt: now.Add(time.Minute)}
	return s, owner, state, realtime, event, now
}

func requireRealtimeCode(t *testing.T, err error, code int) {
	t.Helper()
	errno, ok := err.(common.Errno)
	if !ok || errno.Code != code {
		t.Fatalf("wanted error code %d, got %v", code, err)
	}
}

func TestAIProjectLinkRealtimeDomainBindingAndEvents(t *testing.T) {
	s, owner, state, realtime, approval, now := realtimeDomainFixture(t)
	for _, mutate := range []func(*do.ProjectLinkState, *do.AIAccess, *do.ProjectLinkRealtimeBinding){
		func(_ *do.ProjectLinkState, a *do.AIAccess, _ *do.ProjectLinkRealtimeBinding) { a.AdminID = 2 },
		func(_ *do.ProjectLinkState, a *do.AIAccess, _ *do.ProjectLinkRealtimeBinding) {
			a.PrivateKnowledge = false
		},
		func(st *do.ProjectLinkState, _ *do.AIAccess, _ *do.ProjectLinkRealtimeBinding) {
			st.Links[0].Enabled = false
		},
		func(_ *do.ProjectLinkState, _ *do.AIAccess, b *do.ProjectLinkRealtimeBinding) {
			b.DeviceID = "other-device"
		},
		func(_ *do.ProjectLinkState, _ *do.AIAccess, b *do.ProjectLinkRealtimeBinding) {
			b.InstanceID = "inst_000000000000002"
		},
		func(_ *do.ProjectLinkState, _ *do.AIAccess, b *do.ProjectLinkRealtimeBinding) { b.SwitchEpoch++ },
	} {
		copyState := *state
		copyState.Links = append([]do.ProjectLink(nil), state.Links...)
		copyOwner, binding := owner, realtime.Binding
		mutate(&copyState, &copyOwner, &binding)
		if _, err := s.ValidateRealtimeBinding(&copyState, copyOwner, binding.DeviceID, binding.LinkID, binding.InstanceID, binding.SwitchEpoch); err == nil {
			t.Fatal("invalid or stale realtime binding accepted")
		}
	}
	for _, event := range []do.ProjectLinkRealtimeEvent{
		approval,
		{Type: "stream_delta", LinkID: approval.LinkID, SwitchEpoch: 1, TS: now, Delta: "新回复片段"},
		{Type: "tool_event", LinkID: approval.LinkID, SwitchEpoch: 1, TS: now, ToolName: "read_file", ToolSummary: "读取相对文件 blog-server/api/router/ai_router.go"},
		{Type: "writer_state", LinkID: approval.LinkID, SwitchEpoch: 1, TS: now, WriterState: "running"},
		{Type: "ping", LinkID: approval.LinkID, SwitchEpoch: 1, TS: now},
	} {
		if err := s.ValidateRealtimeEvent(realtime.Binding, event, now); err != nil {
			t.Fatalf("valid %s event rejected: %v", event.Type, err)
		}
	}
	stale := approval
	stale.SwitchEpoch = 2
	requireRealtimeCode(t, s.ValidateRealtimeEvent(realtime.Binding, stale, now), 409)
	for _, mutate := range []func(*do.ProjectLinkRealtimeEvent){
		func(e *do.ProjectLinkRealtimeEvent) { e.Type = "approval_decision" },
		func(e *do.ProjectLinkRealtimeEvent) { e.TS = time.Time{} },
		func(e *do.ProjectLinkRealtimeEvent) { e.TS = now.Add(-6 * time.Minute) },
		func(e *do.ProjectLinkRealtimeEvent) { e.Decision = "allow" },
		func(e *do.ProjectLinkRealtimeEvent) { e.Stage = "activated" },
		func(e *do.ProjectLinkRealtimeEvent) { e.RequestID = "bad" },
		func(e *do.ProjectLinkRealtimeEvent) { e.ToolName = "/bin/sh" },
		func(e *do.ProjectLinkRealtimeEvent) { e.ExpiresAt = now },
		func(e *do.ProjectLinkRealtimeEvent) { e.ExpiresAt = now.Add(6 * time.Minute) },
	} {
		event := approval
		mutate(&event)
		if err := s.ValidateRealtimeEvent(realtime.Binding, event, now); err == nil {
			t.Fatal("malformed or server-only event accepted")
		}
	}
}

func TestAIProjectLinkRealtimeDomainApprovalOneTimeDecision(t *testing.T) {
	for _, decision := range []string{do.ProjectLinkApprovalAllow, do.ProjectLinkApprovalDeny} {
		t.Run(decision, func(t *testing.T) {
			s, owner, _, realtime, event, now := realtimeDomainFixture(t)
			created, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now)
			if err != nil || created.Status != do.ProjectLinkApprovalPending || len(realtime.Approvals) != 1 {
				t.Fatalf("approval not created: %+v %v", created, err)
			}
			retried, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now)
			if err != nil || *retried != *created || len(realtime.Approvals) != 1 {
				t.Fatal("same approval request recreated or changed", err)
			}
			changed := event
			changed.RequestID = "req_0000000000000002"
			_, err = s.CreateRealtimeApproval(realtime, realtime.Binding, changed, now)
			requireRealtimeCode(t, err, 409)
			resolved, err := s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, decision, "用户已核对", now.Add(time.Second))
			if err != nil || resolved.Status != do.ProjectLinkApprovalResolved || resolved.Decision != decision || resolved.ResolvedAt.IsZero() {
				t.Fatalf("approval not resolved: %+v %v", resolved, err)
			}
			// 已决结果的相同重试，即使时间超过原截止也返回首次结果，不延长或修改理由。
			retried, err = s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, decision, "另一个理由", now.Add(2*time.Minute))
			if err != nil || *retried != *resolved {
				t.Fatal("same decision was not idempotent", err)
			}
			other := do.ProjectLinkApprovalAllow
			if decision == other {
				other = do.ProjectLinkApprovalDeny
			}
			_, err = s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, other, "", now.Add(3*time.Second))
			requireRealtimeCode(t, err, 409)
		})
	}
}

func TestAIProjectLinkRealtimeDomainExpiryFailsClosed(t *testing.T) {
	for _, trigger := range []string{"decision", "snapshot", "epoch", "instance"} {
		t.Run(trigger, func(t *testing.T) {
			s, owner, _, realtime, event, now := realtimeDomainFixture(t)
			if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now); err != nil {
				t.Fatal(err)
			}
			checkTime := event.ExpiresAt
			switch trigger {
			case "epoch":
				realtime.Binding.SwitchEpoch++
				checkTime = now.Add(time.Second)
			case "instance":
				realtime.Binding.InstanceID = "inst_000000000000002"
				checkTime = now.Add(time.Second)
			case "snapshot":
				if pending := s.PendingRealtimeApprovals(realtime, checkTime); len(pending) != 0 {
					t.Fatal("expired approval appeared in snapshot")
				}
			}
			_, err := s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, "allow", "", checkTime)
			requireRealtimeCode(t, err, 409)
			approval := realtime.Approvals[0]
			if approval.Status != do.ProjectLinkApprovalExpired || approval.Decision != do.ProjectLinkApprovalDeny {
				t.Fatalf("expired state was not retained: %+v", approval)
			}
			_, err = s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, "deny", "", checkTime)
			requireRealtimeCode(t, err, 409)
		})
	}
}

func TestAIProjectLinkRealtimeDomainRequestOwnershipAndActivePhase(t *testing.T) {
	s, owner, state, realtime, event, _ := realtimeDomainFixture(t)
	for _, phase := range []string{consts.AIProjectLinkInputClaimed, consts.AIProjectLinkInputRunning} {
		state.Inputs = []do.ProjectLinkInput{{RequestID: event.RequestID, LinkID: event.LinkID, AdminID: owner.AdminID, SwitchEpoch: event.SwitchEpoch, Status: phase, Source: consts.AIProjectLinkSourceTerminal}}
		for _, eventType := range []string{"stream_delta", "tool_event", "approval_request"} {
			candidate := event
			candidate.Type = eventType
			if err := s.ValidateRealtimeRequest(state, owner, realtime.Binding, candidate); err != nil {
				t.Fatalf("current %s %s input was rejected: %v", phase, eventType, err)
			}
		}
	}
	for _, mutate := range []func(*do.ProjectLinkState, *do.ProjectLinkRealtimeEvent){
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) { st.Inputs = nil },
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) { st.Inputs[0].AdminID++ },
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) {
			st.Inputs[0].LinkID = "lnk_0000000000000002"
		},
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) { st.Inputs[0].SwitchEpoch++ },
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) {
			st.Inputs[0].Status = consts.AIProjectLinkInputCompleted
		},
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) {
			st.Inputs[0].Status = consts.AIProjectLinkInputUncertain
		},
		func(st *do.ProjectLinkState, _ *do.ProjectLinkRealtimeEvent) {
			st.Links[0].Capabilities.SupportsRemoteApproval = false
		},
		func(_ *do.ProjectLinkState, e *do.ProjectLinkRealtimeEvent) { e.RequestID = "" },
	} {
		copyState := *state
		copyState.Links = append([]do.ProjectLink(nil), state.Links...)
		copyState.Inputs = append([]do.ProjectLinkInput(nil), state.Inputs...)
		candidate := event
		mutate(&copyState, &candidate)
		if err := s.ValidateRealtimeRequest(&copyState, owner, realtime.Binding, candidate); err == nil {
			t.Fatal("inactive, forged or unsupported request was accepted")
		}
	}
	state.Inputs = nil
	for _, eventType := range []string{"ping", "writer_state"} {
		candidate := do.ProjectLinkRealtimeEvent{Type: eventType, LinkID: event.LinkID, SwitchEpoch: event.SwitchEpoch}
		if err := s.ValidateRealtimeRequest(state, owner, realtime.Binding, candidate); err != nil {
			t.Fatalf("request-free %s was rejected: %v", eventType, err)
		}
	}
}

func TestAIProjectLinkRealtimeDomainRedactionBoundariesAndQuota(t *testing.T) {
	s, owner, _, realtime, event, now := realtimeDomainFixture(t)
	for _, summary := range []string{
		`读取 D:\develop\yia-blog\config.yaml`,
		`读取 C:/Users/me/auth.json`,
		`读取 /home/me/secrets.json`,
		`读取 \\server\private\key`,
		`读取 ../private/key`,
		`Authorization: Bearer private-token`,
		`password=unsafe-value`,
		`api_key: sk-exampleprivatekey12345`,
		strings.Repeat("字", do.ProjectLinkRealtimeMaxSummary+1),
	} {
		bad := event
		bad.ToolSummary = summary
		if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, bad, now); err == nil {
			t.Fatalf("unsafe summary accepted: %q", summary)
		}
	}
	tooLong := do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: event.LinkID, SwitchEpoch: 1, TS: now, Delta: strings.Repeat("字", do.ProjectLinkRealtimeMaxDelta+1)}
	if err := s.ValidateRealtimeEvent(realtime.Binding, tooLong, now); err == nil {
		t.Fatal("oversized streaming delta accepted")
	}
	for i := 0; i < do.ProjectLinkRealtimeMaxApprovals; i++ {
		candidate := event
		candidate.ApprovalID = fmt.Sprintf("apr_%016d", i)
		if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, candidate, now); err != nil {
			t.Fatal(err)
		}
	}
	extra := event
	extra.ApprovalID = "apr_limit_0000000001"
	_, err := s.CreateRealtimeApproval(realtime, realtime.Binding, extra, now)
	requireRealtimeCode(t, err, 429)
	foreign := owner
	foreign.AdminID++
	if _, err := s.DecideRealtimeApproval(realtime, foreign, event.LinkID, realtime.Approvals[0].ApprovalID, "allow", "", now); err == nil {
		t.Fatal("foreign owner decided an approval")
	}
	owner.PrivateKnowledge = false
	if _, err := s.DecideRealtimeApproval(realtime, owner, event.LinkID, realtime.Approvals[0].ApprovalID, "allow", "", now); err == nil {
		t.Fatal("non-owner workspace access decided an approval")
	}
	encoded, err := json.Marshal(realtime.Approvals[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{realtime.Binding.DeviceID, realtime.Binding.InstanceID, `"AdminID"`, `"DeviceID"`, `"InstanceID"`, `"lease"`, `"lease_until"`} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("approval JSON leaked private identity: %s", encoded)
		}
	}
}

func TestAIProjectLinkRealtimeDomainDecisionRequiresStillActiveInput(t *testing.T) {
	for _, phase := range []string{consts.AIProjectLinkInputCompleted, consts.AIProjectLinkInputFailed, consts.AIProjectLinkInputUncertain, consts.AIProjectLinkInputQueued} {
		t.Run(phase, func(t *testing.T) {
			s, owner, m1, realtime, event, now := realtimeDomainFixture(t)
			m1.Inputs = []do.ProjectLinkInput{{RequestID: event.RequestID, LinkID: event.LinkID, AdminID: owner.AdminID, SwitchEpoch: event.SwitchEpoch, Status: phase}}
			if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now); err != nil {
				t.Fatal(err)
			}
			_, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, "allow", "", now.Add(time.Second))
			requireRealtimeCode(t, err, 409)
			if realtime.Approvals[0].Status != do.ProjectLinkApprovalPending || realtime.Approvals[0].Decision != "" {
				t.Fatal("rejected allow mutated the approval")
			}
			denied, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, "deny", "请求已结束", now.Add(2*time.Second))
			if err != nil || denied.Decision != "deny" {
				t.Fatal("deny did not remain available", err)
			}
		})
	}
	s, owner, m1, realtime, event, now := realtimeDomainFixture(t)
	m1.Inputs = []do.ProjectLinkInput{{RequestID: event.RequestID, LinkID: event.LinkID, AdminID: owner.AdminID, SwitchEpoch: event.SwitchEpoch, Status: consts.AIProjectLinkInputRunning}}
	if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now); err != nil {
		t.Fatal(err)
	}
	allowed, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, "allow", "", now.Add(time.Second))
	if err != nil || allowed.Decision != "allow" {
		t.Fatal("active request was not allowed", err)
	}
	m1.Inputs[0].Status = consts.AIProjectLinkInputCompleted
	retried, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, "allow", "changed", event.ExpiresAt.Add(time.Second))
	if err != nil || *retried != *allowed {
		t.Fatal("already resolved allow retry lost idempotence", err)
	}
}

func TestAIProjectLinkRealtimeDomainTextBoundaries(t *testing.T) {
	s, owner, _, realtime, event, now := realtimeDomainFixture(t)
	for _, text := range []string{`// comment`, `/api/blog/v1/list`, `fmt.Printf("a\nb")`, `a / b`, `\d+`, `./domain/service`} {
		delta := do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: event.LinkID, SwitchEpoch: event.SwitchEpoch, TS: now, Delta: text}
		if err := s.ValidateRealtimeEvent(realtime.Binding, delta, now); err != nil {
			t.Fatalf("normal delta %q rejected: %v", text, err)
		}
		candidate := event
		candidate.ToolSummary = text
		candidate.Reason = text
		if err := s.ValidateRealtimeEvent(realtime.Binding, candidate, now); err != nil {
			t.Fatalf("normal summary %q rejected: %v", text, err)
		}
	}
	for _, text := range []string{`D:\develop\secret`, `/Users/me/.ssh`, `/home/用户 空间/私有`, `\\server\private`, `../private`, `~/private`, `session.jsonl`, `Bearer secret_token`, `sk-exampleprivatekey12345`, `eyJabcdefghijk.abcdefghijk.abcdefghijk`} {
		for _, field := range []string{"summary", "reason"} {
			candidate := event
			if field == "summary" {
				candidate.ToolSummary = text
			} else {
				candidate.Reason = text
			}
			if err := s.ValidateRealtimeEvent(realtime.Binding, candidate, now); err == nil {
				t.Fatalf("unsafe %s %q accepted", field, text)
			}
		}
	}
	for _, text := range []string{"Bearer secret_token", "sk-exampleprivatekey12345", "eyJabcdefghijk.abcdefghijk.abcdefghijk", string([]byte{0xff}), "bad\x00", strings.Repeat("字", 4097)} {
		delta := do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: event.LinkID, SwitchEpoch: event.SwitchEpoch, TS: now, Delta: text}
		if err := s.ValidateRealtimeEvent(realtime.Binding, delta, now); err == nil {
			t.Fatalf("unsafe delta %q accepted", text)
		}
	}
	for _, field := range []string{"handoff", "session"} {
		candidate := event
		if field == "handoff" {
			candidate.HandoffID = "ho_forged"
		} else {
			candidate.ToSessionID = "sess_forged"
		}
		if err := s.ValidateRealtimeEvent(realtime.Binding, candidate, now); err == nil {
			t.Fatal("device forged handoff identity")
		}
	}
	if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideRealtimeApproval(realtime, owner, event.LinkID, event.ApprovalID, "allow", `/Users/me/.ssh`, now); err == nil {
		t.Fatal("unsafe decision reason accepted")
	}
}

func TestAIProjectLinkRealtimeDomainCredentialValueBoundaries(t *testing.T) {
	s, _, _, realtime, event, now := realtimeDomainFixture(t)
	for _, text := range []string{
		`token := jwt.NewWithClaims(...)`,
		`token := config.Token`,
		`password = ""`,
		`password = os.Getenv("PASSWORD")`,
		`{"password":"","token":""}`,
		`token=[REDACTED]`,
		`api_key="[凭据已隐藏]"`,
		`Bearer [REDACTED]`,
		`Authorization: Bearer [凭据已隐藏]`,
		`{"Authorization":"Bearer [REDACTED]"}`,
		`if password == ""`,
		`if token == nil`,
		`if token === expected`,
	} {
		for _, field := range []string{"delta", "summary", "reason"} {
			t.Run("normal/"+field+"/"+text, func(t *testing.T) {
				candidate := event
				if field == "delta" {
					candidate = do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: event.LinkID, SwitchEpoch: event.SwitchEpoch, TS: now, Delta: text}
				} else if field == "summary" {
					candidate.ToolSummary = text
				} else {
					candidate.Reason = text
				}
				if err := s.ValidateRealtimeEvent(realtime.Binding, candidate, now); err != nil {
					t.Fatalf("normal code or redacted value rejected: %q: %v", text, err)
				}
			})
		}
	}
	for _, text := range []string{
		`Bearer real_token_value`, `{"Authorization":"Bearer real_token_value"}`, `sk-realprivatekey123456`, `eyJabcdefghijk.abcdefghijk.abcdefghijk`,
		`password="actual-password"`, `api_key = "actual-api-value"`, `secret='actual-secret'`,
		`password=unsafe-value`, `password=p@ss(123)`, `secret={raw-secret}`,
		`if password == "actual-password"`, `token := "actual-token-value"`, `{"password":"actual-password"}`,
	} {
		for _, field := range []string{"delta", "summary", "reason"} {
			t.Run("credential/"+field+"/"+text, func(t *testing.T) {
				candidate := event
				if field == "delta" {
					candidate = do.ProjectLinkRealtimeEvent{Type: "stream_delta", LinkID: event.LinkID, SwitchEpoch: event.SwitchEpoch, TS: now, Delta: text}
				} else if field == "summary" {
					candidate.ToolSummary = text
				} else {
					candidate.Reason = text
				}
				if err := s.ValidateRealtimeEvent(realtime.Binding, candidate, now); err == nil {
					t.Fatalf("credential value accepted: %q", text)
				}
			})
		}
	}
}

func TestAIProjectLinkRealtimeDomainAllDecisionsRequireCurrentBinding(t *testing.T) {
	for _, resolved := range []bool{false, true} {
		for _, change := range []string{"epoch", "instance", "disabled", "device", "link"} {
			t.Run(fmt.Sprintf("resolved=%t/%s", resolved, change), func(t *testing.T) {
				s, owner, m1, realtime, event, now := realtimeDomainFixture(t)
				m1.Inputs = []do.ProjectLinkInput{{RequestID: event.RequestID, LinkID: event.LinkID, AdminID: owner.AdminID, SwitchEpoch: event.SwitchEpoch, Status: consts.AIProjectLinkInputRunning}}
				if _, err := s.CreateRealtimeApproval(realtime, realtime.Binding, event, now); err != nil {
					t.Fatal(err)
				}
				if resolved {
					if _, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, "allow", "", now); err != nil {
						t.Fatal(err)
					}
				}
				before := realtime.Approvals[0]
				switch change {
				case "epoch":
					m1.Links[0].SwitchEpoch++
				case "instance":
					m1.Links[0].InstanceID = "inst_000000000000002"
				case "disabled":
					m1.Links[0].Enabled = false
				case "device":
					m1.Links[0].DeviceID = "dev-000000000002"
				case "link":
					m1.Links[0].LinkID = "lnk_0000000000000002"
				}
				for _, decision := range []string{"allow", "deny"} {
					if _, err := s.DecideRealtimeApprovalForRequest(m1, realtime, owner, event.LinkID, event.ApprovalID, decision, "", now.Add(time.Second)); err == nil {
						t.Fatalf("stale %s was accepted", decision)
					}
				}
				if realtime.Approvals[0] != before {
					t.Fatal("stale decision changed approval")
				}
			})
		}
	}
}
