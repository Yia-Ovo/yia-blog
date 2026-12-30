package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// SessionLedgerDigest 与 blog-server/domain/do/ai_project_link.go:214-284 逐字节一致：
// 空切片序列化为 []，时间转 UTC，不含 ContentSHA256 自身。
func SessionLedgerDigest(ledger SessionLedgerView) (string, error) {
	type commandPayload struct {
		Command    string    `json:"command"`
		ExitCode   int       `json:"exit_code"`
		Summary    string    `json:"summary"`
		ExecutedAt time.Time `json:"executed_at"`
	}
	type ledgerPayload struct {
		LedgerID         string           `json:"ledger_id"`
		LinkID           string           `json:"link_id"`
		Engine           string           `json:"engine"`
		NativeSessionID  string           `json:"native_session_id"`
		SwitchEpoch      uint64           `json:"switch_epoch"`
		LedgerSeq        uint64           `json:"ledger_seq"`
		CapturedAt       time.Time        `json:"captured_at"`
		GitHead          string           `json:"git_head"`
		GitBranch        string           `json:"git_branch"`
		GitStatusSummary string           `json:"git_status_summary"`
		GitDiffStat      string           `json:"git_diff_stat"`
		VerifiedCommands []commandPayload `json:"verified_commands"`
		UserDecisions    []string         `json:"user_decisions"`
		UnfinishedItems  []string         `json:"unfinished_items"`
		UncertainItems   []string         `json:"uncertain_items"`
		TranscriptAnchor string           `json:"transcript_anchor"`
	}
	cmds := make([]commandPayload, 0, len(ledger.VerifiedCommands))
	for _, cmd := range ledger.VerifiedCommands {
		cmds = append(cmds, commandPayload{
			Command:    cmd.Command,
			ExitCode:   cmd.ExitCode,
			Summary:    cmd.Summary,
			ExecutedAt: cmd.ExecutedAt.UTC(),
		})
	}
	decisions := ledger.UserDecisions
	if decisions == nil {
		decisions = []string{}
	}
	unfinished := ledger.UnfinishedItems
	if unfinished == nil {
		unfinished = []string{}
	}
	uncertain := ledger.UncertainItems
	if uncertain == nil {
		uncertain = []string{}
	}
	payload := ledgerPayload{
		LedgerID:         ledger.LedgerID,
		LinkID:           ledger.LinkID,
		Engine:           ledger.Engine,
		NativeSessionID:  ledger.NativeSessionID,
		SwitchEpoch:      ledger.SwitchEpoch,
		LedgerSeq:        ledger.LedgerSeq,
		CapturedAt:       ledger.CapturedAt.UTC(),
		GitHead:          ledger.GitHead,
		GitBranch:        ledger.GitBranch,
		GitStatusSummary: ledger.GitStatusSummary,
		GitDiffStat:      ledger.GitDiffStat,
		VerifiedCommands: cmds,
		UserDecisions:    decisions,
		UnfinishedItems:  unfinished,
		UncertainItems:   uncertain,
		TranscriptAnchor: ledger.TranscriptAnchor,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// LedgerViewToReq 将本地 SessionLedgerView 转换为设备端上传请求。
func LedgerViewToReq(instanceID string, view SessionLedgerView) LedgerReq {
	return LedgerReq{
		InstanceID:       instanceID,
		LedgerID:         view.LedgerID,
		LinkID:           view.LinkID,
		Engine:           view.Engine,
		NativeSessionID:  view.NativeSessionID,
		SwitchEpoch:      view.SwitchEpoch,
		LedgerSeq:        view.LedgerSeq,
		CapturedAt:       view.CapturedAt.UTC(),
		GitHead:          view.GitHead,
		GitBranch:        view.GitBranch,
		GitStatusSummary: view.GitStatusSummary,
		GitDiffStat:      view.GitDiffStat,
		VerifiedCommands: view.VerifiedCommands,
		UserDecisions:    view.UserDecisions,
		UnfinishedItems:  view.UnfinishedItems,
		UncertainItems:   view.UncertainItems,
		TranscriptAnchor: view.TranscriptAnchor,
		ContentSHA256:    view.ContentSHA256,
	}
}
