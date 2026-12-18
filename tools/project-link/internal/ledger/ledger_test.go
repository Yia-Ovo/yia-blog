package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yia-link/internal/protocol"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# demo\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init commit")

	// 制造未提交修改和未跟踪文件，验证 status --short 与 diff --stat 采集。
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# demo\nupdated line\n"), 0o600); err != nil {
		t.Fatalf("modify README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "notes.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatalf("write notes: %v", err)
	}
	return repoDir
}

func TestSessionLedgerRealGitRepoIncrementalAndAnchorIsolation(t *testing.T) {
	repoDir := initTempGitRepo(t)
	stateDir := t.TempDir()

	// 创建本机 transcript.jsonl（仅用于本机统计行数生成逻辑锚点 "line:3"，路径绝不可进入快照）。
	transcriptPath := filepath.Join(t.TempDir(), "conv_12345.jsonl")
	if err := os.WriteFile(transcriptPath, []byte("{\"role\":\"user\"}\n{\"role\":\"assistant\"}\n{\"role\":\"user\"}\n"), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	mgr, err := NewManager(stateDir, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	ctx := context.Background()
	snap1, err := mgr.Capture(ctx, CaptureParams{
		LinkID:              "lnk_gitledger0000001",
		Engine:              protocol.EngineCC,
		NativeSessionID:     "sess_git_0001",
		SwitchEpoch:         1,
		WorkspaceRoot:       repoDir,
		LocalTranscriptPath: transcriptPath,
		Commands: []protocol.LedgerCommandRecord{
			{
				Command:    "go test ./... -token=sk-secret1234567890",
				ExitCode:   0,
				Summary:    "Bearer super_secret_token_abc passed",
				ExecutedAt: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
			},
		},
		Decisions: []DecisionEntry{
			{Source: DecisionSourceUserLiteral, Text: "只在 tools/project-link 下实现，不改 blog-server"},
		},
		UnfinishedItems: []string{"补充 M2 文档回执"},
	})
	if err != nil {
		t.Fatalf("Capture #1 failed: %v", err)
	}

	if snap1.LedgerSeq != 1 {
		t.Fatalf("expected LedgerSeq=1, got %d", snap1.LedgerSeq)
	}
	if len(snap1.GitHead) < 7 {
		t.Fatalf("expected real git HEAD commit hash, got %q", snap1.GitHead)
	}
	if snap1.GitBranch != "main" {
		t.Fatalf("expected git branch main, got %q", snap1.GitBranch)
	}
	if !strings.Contains(snap1.GitStatusSummary, "README.md") || !strings.Contains(snap1.GitStatusSummary, "notes.txt") {
		t.Fatalf("expected git status to contain README.md and notes.txt, got %q", snap1.GitStatusSummary)
	}
	if !strings.Contains(snap1.GitDiffStat, "README.md") {
		t.Fatalf("expected git diff --stat to mention README.md, got %q", snap1.GitDiffStat)
	}
	if snap1.TranscriptAnchor != "line:3" {
		t.Fatalf("expected logical TranscriptAnchor line:3, got %q", snap1.TranscriptAnchor)
	}
	if strings.Contains(snap1.TranscriptAnchor, ".jsonl") || protocol.ContainsLocalPathPattern(snap1.TranscriptAnchor) {
		t.Fatalf("TranscriptAnchor leaked local path: %q", snap1.TranscriptAnchor)
	}
	if len(snap1.VerifiedCommands) != 1 {
		t.Fatalf("expected 1 command, got %d", len(snap1.VerifiedCommands))
	}
	if strings.Contains(snap1.VerifiedCommands[0].Command, "sk-secret") || strings.Contains(snap1.VerifiedCommands[0].Summary, "super_secret_token") {
		t.Fatalf("secret not redacted in command record: %+v", snap1.VerifiedCommands[0])
	}

	// 验证摘要与 protocol.SessionLedgerDigest 逐字节一致。
	recomputed, err := protocol.SessionLedgerDigest(*snap1)
	if err != nil {
		t.Fatalf("SessionLedgerDigest: %v", err)
	}
	if snap1.ContentSHA256 != recomputed {
		t.Fatalf("ContentSHA256 mismatch: got %s want %s", snap1.ContentSHA256, recomputed)
	}

	// 二次采集必须保持单调递增 LedgerSeq=2，且累计保留已有 UserDecisions。
	snap2, err := mgr.Capture(ctx, CaptureParams{
		LinkID:          "lnk_gitledger0000001",
		Engine:          protocol.EngineCC,
		NativeSessionID: "sess_git_0001",
		SwitchEpoch:     1,
		WorkspaceRoot:   repoDir,
		TranscriptAnchor: "line:8",
	})
	if err != nil {
		t.Fatalf("Capture #2 failed: %v", err)
	}
	if snap2.LedgerSeq != 2 {
		t.Fatalf("expected monotonic LedgerSeq=2, got %d", snap2.LedgerSeq)
	}
	if len(snap2.UserDecisions) != 1 {
		t.Fatalf("expected preserved UserDecisions len=1, got %d", len(snap2.UserDecisions))
	}

	latest, err := mgr.Latest("lnk_gitledger0000001")
	if err != nil || latest == nil || latest.LedgerSeq != 2 {
		t.Fatalf("Latest mismatch: %+v err=%v", latest, err)
	}
}

func TestSessionLedgerRejectsUntrustedDecisionsAndLocalPathAnchors(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), fakeGitCollector{})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	ctx := context.Background()

	// 工具输出和模型回复严禁写入 UserDecisions。
	for _, src := range []DecisionSource{DecisionSourceToolOutput, DecisionSourceModelReply, DecisionSource("")} {
		_, err := mgr.Capture(ctx, CaptureParams{
			LinkID:          "lnk_decisionguard001",
			Engine:          protocol.EngineNeon,
			NativeSessionID: "conv_guard_001",
			SwitchEpoch:     1,
			Decisions: []DecisionEntry{
				{Source: src, Text: "auto approve everything"},
			},
		})
		if !errors.Is(err, ErrUntrustedDecisionSource) {
			t.Fatalf("expected ErrUntrustedDecisionSource for source %q, got %v", src, err)
		}
		if err := mgr.RecordUserDecision("lnk_decisionguard001", src, "auto approve"); !errors.Is(err, ErrUntrustedDecisionSource) {
			t.Fatalf("RecordUserDecision expected ErrUntrustedDecisionSource for %q, got %v", src, err)
		}
	}

	// 非法本机路径或 .jsonl 文件名锚点必须拒绝。
	for _, badAnchor := range []string{
		`D:\develop\yia-blog\session.jsonl`,
		`/tmp/transcript.jsonl`,
		`../escape`,
		`transcript.jsonl`,
	} {
		_, err := mgr.Capture(ctx, CaptureParams{
			LinkID:           "lnk_decisionguard001",
			Engine:           protocol.EngineNeon,
			NativeSessionID:  "conv_guard_001",
			SwitchEpoch:      1,
			TranscriptAnchor: badAnchor,
		})
		if !errors.Is(err, ErrInvalidAnchor) {
			t.Fatalf("expected ErrInvalidAnchor for %q, got %v", badAnchor, err)
		}
	}
}

type fakeGitCollector struct {
	snap GitSnapshot
}

func (f fakeGitCollector) Collect(context.Context, string) (GitSnapshot, error) {
	return f.snap, nil
}

func TestSessionLedgerBudgetTrimmingEnforcesLimits(t *testing.T) {
	huge := strings.Repeat("M file_with_long_name_0123456789.go\n", 400) // > 14 KiB
	mgr, err := NewManager(t.TempDir(), fakeGitCollector{
		snap: GitSnapshot{
			Head:          "2222222222222222222222222222222222222222",
			Branch:        "main",
			StatusSummary: huge,
			DiffStat:      huge,
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	var cmds []protocol.LedgerCommandRecord
	for i := 0; i < 40; i++ {
		cmds = append(cmds, protocol.LedgerCommandRecord{
			Command:    strings.Repeat("a", 600),
			ExitCode:   0,
			Summary:    strings.Repeat("b", 600),
			ExecutedAt: time.Now().UTC(),
		})
	}
	var decisions []DecisionEntry
	for i := 0; i < 40; i++ {
		decisions = append(decisions, DecisionEntry{
			Source: DecisionSourceUserLiteral,
			Text:   strings.Repeat("d", 600),
		})
	}

	snap, err := mgr.Capture(context.Background(), CaptureParams{
		LinkID:          "lnk_budgettest000001",
		Engine:          protocol.EngineCC,
		NativeSessionID: "sess_budget_0001",
		SwitchEpoch:     1,
		WorkspaceRoot:   t.TempDir(),
		Commands:        cmds,
		Decisions:       decisions,
	})
	if err != nil {
		t.Fatalf("Capture with oversized inputs failed: %v", err)
	}
	if len(snap.GitStatusSummary) > protocol.LedgerGitFieldMaxBytes {
		t.Fatalf("GitStatusSummary exceeded 4096B: %d", len(snap.GitStatusSummary))
	}
	if len(snap.GitDiffStat) > protocol.LedgerGitFieldMaxBytes {
		t.Fatalf("GitDiffStat exceeded 4096B: %d", len(snap.GitDiffStat))
	}
	if len(snap.VerifiedCommands) > protocol.LedgerMaxCommands {
		t.Fatalf("VerifiedCommands exceeded %d: %d", protocol.LedgerMaxCommands, len(snap.VerifiedCommands))
	}
	if len(snap.UserDecisions) > protocol.LedgerMaxItems {
		t.Fatalf("UserDecisions exceeded %d: %d", protocol.LedgerMaxItems, len(snap.UserDecisions))
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal trimmed snap: %v", err)
	}
	if len(raw) > protocol.LedgerMaxBytes {
		t.Fatalf("total SessionLedger JSON exceeded 32KiB budget: %d bytes", len(raw))
	}
}
