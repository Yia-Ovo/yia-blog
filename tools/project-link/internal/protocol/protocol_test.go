package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// TestSessionLedgerDigestGoldenVector 锁定与 M1 blog-server/domain/do/ai_project_link.go:214-284
// 逐字节一致的规范 JSON 与 SHA-256 摘要向量。
func TestSessionLedgerDigestGoldenVector(t *testing.T) {
	cst := time.FixedZone("UTC+8", 8*3600)
	capturedLocal := time.Date(2026, 12, 18, 20, 30, 0, 0, cst) // 2026-12-18T12:30:00Z
	executedLocal := time.Date(2026, 12, 18, 20, 29, 0, 0, cst) // 2026-12-18T12:29:00Z

	// 故意使用 nil 切片验证序列化为空数组 []，以及非 UTC 时区转 UTC，且忽略 ContentSHA256 字段。
	ledger := SessionLedgerView{
		LedgerID:         "ldg_0123456789abcdef",
		LinkID:           "lnk_0123456789abcdef",
		Engine:           EngineCC,
		NativeSessionID:  "sess_claude_0001",
		SwitchEpoch:      1,
		LedgerSeq:        3,
		CapturedAt:       capturedLocal,
		GitHead:          "1111111111111111111111111111111111111111",
		GitBranch:        "main",
		GitStatusSummary: " M tools/project-link/go.mod",
		GitDiffStat:      " tools/project-link/go.mod | 3 +++",
		VerifiedCommands: []LedgerCommandRecord{
			{
				Command:    "go test ./...",
				ExitCode:   0,
				Summary:    "ok",
				ExecutedAt: executedLocal,
			},
		},
		UserDecisions:    []string{"keep zero third-party deps"},
		UnfinishedItems:  nil,
		UncertainItems:   nil,
		TranscriptAnchor: "line:42",
		ContentSHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}

	// 与 M1 do.SessionLedgerDigest 完全一致的规范 JSON 字节流。
	const expectedCanonicalJSON = `{"ledger_id":"ldg_0123456789abcdef","link_id":"lnk_0123456789abcdef","engine":"cc","native_session_id":"sess_claude_0001","switch_epoch":1,"ledger_seq":3,"captured_at":"2026-12-18T12:30:00Z","git_head":"1111111111111111111111111111111111111111","git_branch":"main","git_status_summary":" M tools/project-link/go.mod","git_diff_stat":" tools/project-link/go.mod | 3 +++","verified_commands":[{"command":"go test ./...","exit_code":0,"summary":"ok","executed_at":"2026-12-18T12:29:00Z"}],"user_decisions":["keep zero third-party deps"],"unfinished_items":[],"uncertain_items":[],"transcript_anchor":"line:42"}`
	sum := sha256.Sum256([]byte(expectedCanonicalJSON))
	expectedHex := hex.EncodeToString(sum[:])

	got, err := SessionLedgerDigest(ledger)
	if err != nil {
		t.Fatalf("SessionLedgerDigest error: %v", err)
	}
	if got != expectedHex {
		t.Fatalf("digest mismatch:\ngot:  %s\nwant: %s", got, expectedHex)
	}

	// 修改 ContentSHA256 不得影响计算结果。
	ledger.ContentSHA256 = ""
	got2, err := SessionLedgerDigest(ledger)
	if err != nil {
		t.Fatalf("SessionLedgerDigest(empty hash) error: %v", err)
	}
	if got2 != expectedHex {
		t.Fatalf("digest changed when ContentSHA256 cleared: got %s, want %s", got2, expectedHex)
	}

	// 空 VerifiedCommands 也必须序列化为 [] 而非 null。
	emptyLedger := SessionLedgerView{
		LedgerID:        "ldg_empty0000000000",
		LinkID:          "lnk_empty0000000000",
		Engine:          EngineNeon,
		NativeSessionID: "conv_neon_0001",
		SwitchEpoch:     2,
		LedgerSeq:       1,
		CapturedAt:      time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
	}
	const expectedEmptyJSON = `{"ledger_id":"ldg_empty0000000000","link_id":"lnk_empty0000000000","engine":"neon","native_session_id":"conv_neon_0001","switch_epoch":2,"ledger_seq":1,"captured_at":"2026-12-18T00:00:00Z","git_head":"","git_branch":"","git_status_summary":"","git_diff_stat":"","verified_commands":[],"user_decisions":[],"unfinished_items":[],"uncertain_items":[],"transcript_anchor":""}`
	emptySum := sha256.Sum256([]byte(expectedEmptyJSON))
	gotEmpty, err := SessionLedgerDigest(emptyLedger)
	if err != nil {
		t.Fatalf("SessionLedgerDigest(empty) error: %v", err)
	}
	if gotEmpty != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("empty ledger digest mismatch: got %s, want %s", gotEmpty, hex.EncodeToString(emptySum[:]))
	}
}

// TestProtocolJSONFieldContractsGolden 锁定全部 8 条设备端 DTO 字段名与 M1 ai_project_link_dto.go 1:1 一致。
func TestProtocolJSONFieldContractsGolden(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	allow := true
	caps := Capabilities{
		Protocol:               ProtocolStreamJSON,
		SupportsResume:         true,
		SupportsInterrupt:      true,
		SupportsAttachments:    false,
		SupportsRemoteApproval: true,
	}

	cases := []struct {
		name     string
		value    any
		wantKeys []string
	}{
		{
			name: "Envelope",
			value: Envelope[map[string]any]{
				Code:   CodeOK,
				Msg:    "OK",
				ErrMsg: "",
				Data:   map[string]any{},
			},
			wantKeys: []string{"code", "msg", "err_msg", "data"},
		},
		{
			name: "RegisterReq",
			value: RegisterReq{
				LinkID:           "lnk_0123456789abcdef",
				ProjectID:        "yia-blog",
				WorkspaceID:      "ws_0123456789abcdef01234567",
				WorkspaceLabel:   "yia-blog (main)",
				Engine:           EngineCC,
				NativeSessionID:  "sess_01234567",
				InstanceID:       "inst_0123456789abcdef",
				AllowSolFallback: &allow,
				Capabilities:     caps,
				HistoryAnchor:    "line:10",
			},
			wantKeys: []string{
				"link_id", "project_id", "workspace_id", "workspace_label",
				"engine", "native_session_id", "instance_id", "allow_sol_fallback",
				"capabilities", "history_anchor",
			},
		},
		{
			name: "DeviceDisableReq",
			value: DeviceDisableReq{
				LinkID:     "lnk_0123456789abcdef",
				InstanceID: "inst_0123456789abcdef",
			},
			wantKeys: []string{"link_id", "instance_id"},
		},
		{
			name: "HeartbeatReq",
			value: HeartbeatReq{
				LinkID:       "lnk_0123456789abcdef",
				InstanceID:   "inst_0123456789abcdef",
				SwitchEpoch:  1,
				WriterState:  WriterIdle,
				Capabilities: &caps,
			},
			wantKeys: []string{"link_id", "instance_id", "switch_epoch", "writer_state", "capabilities"},
		},
		{
			name: "MirrorInputReq",
			value: MirrorInputReq{
				LinkID:      "lnk_0123456789abcdef",
				RequestID:   "req_0123456789abcdef",
				InstanceID:  "inst_0123456789abcdef",
				SwitchEpoch: 1,
				Content:     "run tests",
				Status:      InputRunning,
				TurnID:      "turn_1",
				Answer:      "ok",
				Message:     "running",
			},
			wantKeys: []string{"link_id", "request_id", "instance_id", "switch_epoch", "content", "status", "turn_id", "answer", "message"},
		},
		{
			name: "ClaimReq",
			value: ClaimReq{
				LinkID:      "lnk_0123456789abcdef",
				InstanceID:  "inst_0123456789abcdef",
				SwitchEpoch: 1,
			},
			wantKeys: []string{"link_id", "instance_id", "switch_epoch"},
		},
		{
			name: "ClaimResp",
			value: ClaimResp{
				Input:      &InputView{RequestID: "req_0123456789abcdef"},
				Lease:      "lease_tok",
				LeaseUntil: now,
			},
			wantKeys: []string{"input", "lease", "lease_until"},
		},
		{
			name: "ReportReq",
			value: ReportReq{
				LinkID:      "lnk_0123456789abcdef",
				RequestID:   "req_0123456789abcdef",
				InstanceID:  "inst_0123456789abcdef",
				SwitchEpoch: 1,
				Lease:       "lease_tok",
				Phase:       InputCompleted,
				TurnID:      "turn_1",
				Answer:      "done",
				Message:     "ok",
			},
			wantKeys: []string{"link_id", "request_id", "instance_id", "switch_epoch", "lease", "phase", "turn_id", "answer", "message"},
		},
		{
			name: "ReportResp",
			value: ReportResp{
				Input:         InputView{RequestID: "req_0123456789abcdef"},
				StaleArchived: true,
			},
			wantKeys: []string{"input", "stale_archived"},
		},
		{
			name: "LedgerReq",
			value: LedgerReq{
				InstanceID:       "inst_0123456789abcdef",
				LedgerID:         "ldg_0123456789abcdef",
				LinkID:           "lnk_0123456789abcdef",
				Engine:           EngineCC,
				NativeSessionID:  "sess_01234567",
				SwitchEpoch:      1,
				LedgerSeq:        1,
				CapturedAt:       now,
				GitHead:          "abc",
				GitBranch:        "main",
				GitStatusSummary: "M a.go",
				GitDiffStat:      "1 file changed",
				VerifiedCommands: []LedgerCommandRecord{{Command: "go test", ExitCode: 0, Summary: "ok", ExecutedAt: now}},
				UserDecisions:    []string{"ok"},
				UnfinishedItems:  []string{"m3"},
				UncertainItems:   []string{"none"},
				TranscriptAnchor: "line:10",
				ContentSHA256:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			},
			wantKeys: []string{
				"instance_id", "ledger_id", "link_id", "engine", "native_session_id",
				"switch_epoch", "ledger_seq", "captured_at", "git_head", "git_branch",
				"git_status_summary", "git_diff_stat", "verified_commands", "user_decisions",
				"unfinished_items", "uncertain_items", "transcript_anchor", "content_sha256",
			},
		},
		{
			name: "AckStopReq",
			value: AckStopReq{
				HandoffID:   "hoff_0123456789abcdef",
				InstanceID:  "inst_0123456789abcdef",
				LedgerID:    "ldg_0123456789abcdef",
				SolReady:    true,
				ToSessionID: "codex_thread_0001",
			},
			wantKeys: []string{"handoff_id", "instance_id", "ledger_id", "sol_ready", "to_session_id"},
		},
		{
			name: "AckStopResp",
			value: AckStopResp{
				Handoff: HandoffView{HandoffID: "hoff_0123456789abcdef"},
				Link:    LinkView{LinkID: "lnk_0123456789abcdef"},
			},
			wantKeys: []string{"handoff", "link"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("marshal %s: %v", tc.name, err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal %s: %v", tc.name, err)
			}
			wantSet := make(map[string]bool, len(tc.wantKeys))
			for _, k := range tc.wantKeys {
				wantSet[k] = true
			}
			gotSet := make(map[string]bool, len(got))
			for k := range got {
				gotSet[k] = true
			}
			if !reflect.DeepEqual(gotSet, wantSet) {
				t.Fatalf("%s JSON keys mismatch:\ngot:  %v\nwant: %v", tc.name, gotSet, wantSet)
			}
		})
	}
}

func TestValidationHelpersRejectLocalPaths(t *testing.T) {
	badAnchors := []string{
		`D:\develop\yia-blog\transcript.jsonl`,
		`/home/user/.claude/transcript.jsonl`,
		`../secret.jsonl`,
		`~/session.jsonl`,
		`transcript.jsonl`,
		`C:/Users/me/file`,
	}
	for _, bad := range badAnchors {
		if IsValidAnchor(bad) {
			t.Errorf("expected IsValidAnchor(%q) == false", bad)
		}
	}
	goodAnchors := []string{"", "line:128", "turn:4", "offset:4096"}
	for _, good := range goodAnchors {
		if !IsValidAnchor(good) {
			t.Errorf("expected IsValidAnchor(%q) == true", good)
		}
	}
}
