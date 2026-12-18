package realtime

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"yia-link/internal/ledger"
)

var (
	reJWT            = regexp.MustCompile(`\beyJ[a-zA-Z0-9_-]{8,}\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+\b`)
	reWinDrivePath   = regexp.MustCompile(`(?i)(^|[\s"'=:(\[{,])([a-z]:[\\/][^\s"'` + "`" + `,;)}\]]*)`)
	reUNCPath        = regexp.MustCompile(`\\\\[^\s"'` + "`" + `,;)}\]]+`)
	reUnixSysPath    = regexp.MustCompile(`(^|[\s"'=:(\[{,])(/(?:Users|home|etc|var|tmp|root|opt|proc|sys|Library|private|mnt|cygdrive|usr|bin|sbin)(?:/[^\s"'` + "`" + `,;)}\]]*)?)`)
	reHomePath       = regexp.MustCompile(`~[\\/][^\s"'` + "`" + `,;)}\]]*`)
	reParentTraverse = regexp.MustCompile(`(?:\.\.[\\/])+[^\s"'` + "`" + `,;)}\]]*`)
	reJSONLFile      = regexp.MustCompile(`[^\s"'` + "`" + `,;)}\]]*\.jsonl\b`)
	reLeadingSlash   = regexp.MustCompile(`(^|[\s"'=:(\[{,])/`)
)

// SanitizeToolName 将工具名规范化为符合服务端正则 ^[a-zA-Z0-9_.-]{1,80}$ 的安全名称。
func SanitizeToolName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "tool"
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= MaxToolNameRunes {
			break
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "tool"
	}
	return out
}

// SanitizeDelta 清理流式正文中的密钥与非法控制字符，保留正常代码与 Markdown 内容。
func SanitizeDelta(raw string) string {
	if raw == "" {
		return ""
	}
	out := strings.ToValidUTF8(raw, "\uFFFD")
	out = redactAllSecrets(out)
	out = stripIllegalControls(out)
	return truncateRunes(out, MaxDeltaRunes)
}

// SanitizeToolSummary 在上送 tool_summary 前彻底剥离本机绝对路径、目录穿越、.jsonl 路径与密钥。
func SanitizeToolSummary(raw string) string {
	if raw == "" {
		return ""
	}
	out := strings.ToValidUTF8(raw, "\uFFFD")
	out = redactAllSecrets(out)
	out = reWinDrivePath.ReplaceAllString(out, "${1}[path]")
	out = reUNCPath.ReplaceAllString(out, "[path]")
	out = reUnixSysPath.ReplaceAllString(out, "${1}[path]")
	out = reHomePath.ReplaceAllString(out, "[path]")
	out = reParentTraverse.ReplaceAllString(out, "[path]")
	out = reJSONLFile.ReplaceAllString(out, "[transcript]")
	// 统一清理残余反斜杠与行首/分隔符后裸根路径，确保满足最严苛的本机路径防泄露约束。
	out = strings.ReplaceAll(out, `\`, "/")
	out = reLeadingSlash.ReplaceAllString(out, "${1}[path]/")
	out = stripIllegalControls(out)
	out = strings.TrimSpace(out)
	return truncateRunes(out, MaxToolSummaryRunes)
}

// FormatToolSummary 从工具名和原始 JSON 参数中生成脱敏、不含本机绝对路径的可读摘要。
func FormatToolSummary(toolName string, rawArgs json.RawMessage) string {
	safeName := SanitizeToolName(toolName)
	trimmed := strings.TrimSpace(string(rawArgs))
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return safeName
	}

	var m map[string]any
	if err := json.Unmarshal(rawArgs, &m); err != nil || len(m) == 0 {
		s := SanitizeToolSummary(trimmed)
		if s == "" {
			return safeName
		}
		return s
	}

	// 优先提取命令类参数；对路径类键做显式脱敏，避免泄露本机绝对目录。
	for _, cmdKey := range []string{"CommandLine", "commandLine", "command", "cmd"} {
		if v, ok := m[cmdKey].(string); ok && strings.TrimSpace(v) != "" {
			summary := SanitizeToolSummary(fmt.Sprintf("%s: %s", safeName, v))
			if summary != "" {
				return summary
			}
		}
	}

	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "key") {
			parts = append(parts, k+"=[REDACTED]")
			continue
		}
		if strings.Contains(lower, "path") || strings.Contains(lower, "dir") || strings.Contains(lower, "cwd") || strings.Contains(lower, "file") {
			parts = append(parts, k+"=[path]")
			continue
		}
		switch v := m[k].(type) {
		case string:
			parts = append(parts, fmt.Sprintf("%s=%s", k, truncateRunes(v, 120)))
		case float64, bool:
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		default:
			parts = append(parts, k+"=<object>")
		}
	}

	summary := SanitizeToolSummary(fmt.Sprintf("%s(%s)", safeName, strings.Join(parts, ", ")))
	if summary == "" {
		return safeName
	}
	return summary
}

func redactAllSecrets(raw string) string {
	out := ledger.RedactSecrets(raw)
	out = reJWT.ReplaceAllString(out, "[REDACTED]")
	return out
}

func stripIllegalControls(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}
