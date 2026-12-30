package ledger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
	"yia-link/internal/protocol"
)

// RedactSecrets 对 Git 摘要、命令输出或决策文本做基础凭据脱敏。
func RedactSecrets(raw string) string {
	if raw == "" {
		return ""
	}
	out := reBearerToken.ReplaceAllString(raw, "$1 [REDACTED]")
	out = reKnownPrefix.ReplaceAllString(out, "[REDACTED]")
	out = reKeyValuePair.ReplaceAllString(out, "$1$2[REDACTED]")
	return out
}

// SanitizeTranscriptAnchor 校验逻辑锚点，严禁携带本机路径、目录穿越或 .jsonl 文件名。
func SanitizeTranscriptAnchor(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !protocol.IsValidAnchor(raw) {
		return "", fmt.Errorf("%w: %q", ErrInvalidAnchor, raw)
	}
	return raw, nil
}

// ComputeTranscriptAnchorFromFile 在本机统计 transcript 行数，仅返回逻辑位置 "line:<N>"。
func ComputeTranscriptAnchorFromFile(localTranscriptPath string) string {
	localTranscriptPath = strings.TrimSpace(localTranscriptPath)
	if localTranscriptPath == "" {
		return ""
	}
	f, err := os.Open(localTranscriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	reader := bufio.NewReader(io.LimitReader(f, 16<<20))
	lines := 0
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			lines++
		}
		if err != nil {
			break
		}
	}
	if lines == 0 {
		return "line:0"
	}
	return fmt.Sprintf("line:%d", lines)
}

func appendLimitedCommands(existing, incoming []protocol.LedgerCommandRecord, maxCount int) []protocol.LedgerCommandRecord {
	out := cloneCommands(existing)
	for _, rec := range incoming {
		cmd := strings.TrimSpace(RedactSecrets(rec.Command))
		if cmd == "" {
			continue
		}
		execAt := rec.ExecutedAt
		if execAt.IsZero() {
			execAt = time.Now().UTC()
		} else {
			execAt = execAt.UTC()
		}
		out = append(out, protocol.LedgerCommandRecord{
			Command:    truncateUTF8Bytes(cmd, protocol.LedgerCommandMaxBytes, "..."),
			ExitCode:   rec.ExitCode,
			Summary:    truncateUTF8Bytes(strings.TrimSpace(RedactSecrets(rec.Summary)), protocol.LedgerCommandMaxBytes, "..."),
			ExecutedAt: execAt,
		})
	}
	if len(out) > maxCount {
		out = out[len(out)-maxCount:]
	}
	return out
}

func appendLimitedStrings(existing, incoming []string, maxCount, maxBytes int) []string {
	out := cloneStrings(existing)
	for _, item := range incoming {
		cleaned := strings.TrimSpace(RedactSecrets(item))
		if cleaned == "" {
			continue
		}
		cleaned = truncateUTF8Bytes(cleaned, maxBytes, "...")
		// 避免连续写入完全相同的重复条目。
		if len(out) > 0 && out[len(out)-1] == cleaned {
			continue
		}
		out = append(out, cleaned)
	}
	if len(out) > maxCount {
		out = out[len(out)-maxCount:]
	}
	return out
}

func cloneCommands(in []protocol.LedgerCommandRecord) []protocol.LedgerCommandRecord {
	out := make([]protocol.LedgerCommandRecord, len(in))
	copy(out, in)
	return out
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// enforceTotalBudget 确保单条 SessionLedger 序列化后总字节数严格 <= 32 KiB（含 64 字节摘要预留）。
func enforceTotalBudget(view *protocol.SessionLedgerView) error {
	// 预留固定 64 字符 ContentSHA256 空间进行预算测算。
	probe := *view
	probe.ContentSHA256 = strings.Repeat("0", 64)

	withinBudget := func() (bool, error) {
		probe = *view
		probe.ContentSHA256 = strings.Repeat("0", 64)
		raw, err := json.Marshal(probe)
		if err != nil {
			return false, err
		}
		return len(raw) <= protocol.LedgerMaxBytes, nil
	}

	ok, err := withinBudget()
	if err != nil || ok {
		return err
	}

	// 1. 优先裁剪较长的 GitDiffStat 与 GitStatusSummary。
	for _, limit := range []int{2048, 1024, 512, 256} {
		view.GitDiffStat = truncateUTF8Bytes(view.GitDiffStat, limit, truncationSuffix)
		view.GitStatusSummary = truncateUTF8Bytes(view.GitStatusSummary, limit, truncationSuffix)
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}

	// 2. 再按从旧到新裁剪命令记录与待办列表（尽量保留最近的用户原话决策）。
	for len(view.VerifiedCommands) > 0 {
		view.VerifiedCommands = view.VerifiedCommands[1:]
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}
	for len(view.UnfinishedItems) > 0 || len(view.UncertainItems) > 0 {
		if len(view.UnfinishedItems) > 0 {
			view.UnfinishedItems = view.UnfinishedItems[1:]
		}
		if len(view.UncertainItems) > 0 {
			view.UncertainItems = view.UncertainItems[1:]
		}
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}
	for len(view.UserDecisions) > 0 {
		view.UserDecisions = view.UserDecisions[1:]
		if ok, err = withinBudget(); err != nil || ok {
			return err
		}
	}

	view.GitDiffStat = ""
	view.GitStatusSummary = ""
	ok, err = withinBudget()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("session ledger exceeds 32KiB budget even after trimming")
	}
	return nil
}

// truncateUTF8Bytes 按 UTF-8 字符边界安全截断字符串，保证结果字节长度 <= maxBytes。
func truncateUTF8Bytes(s string, maxBytes int, suffix string) string {
	if maxBytes <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if len(suffix) >= maxBytes {
		suffix = ""
	}
	target := maxBytes - len(suffix)
	cut := 0
	for i := range s {
		if i > target {
			break
		}
		cut = i
	}
	// 处理单字符即超过 target 的边界情况。
	if cut == 0 {
		_, size := utf8.DecodeRuneInString(s)
		if size <= target {
			cut = size
		}
	}
	return s[:cut] + suffix
}
