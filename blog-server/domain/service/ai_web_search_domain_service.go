package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	webSearchSecretPattern      = regexp.MustCompile(`(?i)(?:bearer\s+[a-z0-9._-]{12,}|sk-[a-z0-9_-]{12,}|(?:api[_-]?key|password|secret|token)\s*[:=]\s*["']?[a-z0-9._/-]{8,})`)
	webSearchQuizAnswerPattern  = regexp.MustCompile(`(?i)^[\s0-9a-h对错√×、，,;；.。:/\-()（）]+$`)
	webSearchShortNonQueries    = map[string]bool{
		"继续": true, "下一题": true, "下一组": true, "再来一题": true, "再来一组": true,
		"开始": true, "好的": true, "好": true, "行": true, "收到": true, "谢谢": true, "谢谢你": true,
		"连接测试": true, "测试": true, "ok": true, "okay": true, "yes": true, "no": true, "continue": true, "next": true,
	}
	webSearchProjectExternalSignals = []string{
		"http://", "https://", "联网", "网上", "搜索", "搜一下", "最新", "新闻", "公告", "发布",
		"版本", "政策", "法规", "法律", "条文", "原文", "官网", "真题", "大纲",
		"2025", "2026", "2027", "今年", "近期", "今天",
	}
)

// ResolveWebSearchMode 根据显式覆盖位与领域默认规则判定本轮是否联网。
// requested 为 nil 时启用默认智能联网（explicit=false）；非 nil 时严格按调用方覆盖（explicit=true）。
func (s *AIDomainService) ResolveWebSearchMode(requested *bool, content, contextMode string) (shouldSearch bool, explicit bool) {
	if requested != nil {
		return *requested, true
	}
	return s.ShouldAutoWebSearch(content, contextMode), false
}

// ShouldAutoWebSearch 在未显式指定开关时决定是否自动执行公开联网搜索：
// 跳过含凭据、极短口令/纯选项、整段粘贴代码，并在项目资料模式下仅对外部/时效问题触发，避免延迟与隐私外泄。
func (s *AIDomainService) ShouldAutoWebSearch(content, contextMode string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return false
	}
	if webSearchSecretPattern.MatchString(trimmed) || strings.Contains(trimmed, "-----BEGIN ") {
		return false
	}
	lower := strings.ToLower(trimmed)
	if webSearchShortNonQueries[lower] {
		return false
	}
	if len([]rune(trimmed)) < 4 || webSearchQuizAnswerPattern.MatchString(trimmed) {
		return false
	}
	if looksLikePastedCodeOrTrace(trimmed) {
		return false
	}
	if contextMode == consts.AIContextProject {
		for _, signal := range webSearchProjectExternalSignals {
			if strings.Contains(lower, signal) {
				return true
			}
		}
		return false
	}
	return true
}

func looksLikePastedCodeOrTrace(text string) bool {
	if strings.Contains(text, "```") {
		return true
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 5 {
		return false
	}
	codeLines := 0
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "func ") || strings.HasPrefix(l, "package ") || strings.HasPrefix(l, "import ") ||
			strings.HasPrefix(l, "panic:") || strings.HasPrefix(l, "goroutine ") || strings.HasPrefix(l, "Traceback") ||
			strings.HasPrefix(l, "at ") || strings.HasSuffix(l, "{") || strings.HasSuffix(l, "}") {
			codeLines++
		}
	}
	return codeLines >= 2
}

// PrepareWebSearchQuery 仅从当前用户问题提炼脱敏短查询词，防止将凭据或超长文本外发给搜索引擎。
func (s *AIDomainService) PrepareWebSearchQuery(raw string) (string, error) {
	cleaned := webSearchSecretPattern.ReplaceAllString(raw, " ")
	var builder strings.Builder
	for _, r := range cleaned {
		if unicode.IsControl(r) {
			builder.WriteByte(' ')
			continue
		}
		builder.WriteRune(r)
	}
	query := strings.Join(strings.Fields(builder.String()), " ")
	if query == "" {
		return "", common.ParamErr.WithMsg("联网搜索词为空。")
	}
	runes := []rune(query)
	if len(runes) > consts.AIWebSearchMaxQueryRunes {
		query = strings.TrimSpace(string(runes[:consts.AIWebSearchMaxQueryRunes]))
	}
	if query == "" {
		return "", common.ParamErr.WithMsg("联网搜索词为空。")
	}
	return query, nil
}

// NormalizeWebSearchResults 只接受公网 HTTP/HTTPS 来源，去重并裁剪文本后转换为受控 AISource。
func (s *AIDomainService) NormalizeWebSearchResults(results []do.AIWebSearchResult, maxResults int, now time.Time) []do.AISource {
	if maxResults <= 0 || maxResults > 8 {
		maxResults = consts.AIWebSearchMaxResults
	}
	seen := map[string]bool{}
	sources := make([]do.AISource, 0, min(len(results), maxResults))
	for _, item := range results {
		if len(sources) >= maxResults {
			break
		}
		link, ok := normalizePublicWebURL(item.URL)
		if !ok || seen[link] {
			continue
		}
		title := compactWebText(item.Title, 160)
		snippet := compactWebText(item.Snippet, 600)
		if title == "" && snippet == "" {
			continue
		}
		seen[link] = true
		excerpt := title
		if snippet != "" {
			if excerpt != "" {
				excerpt += "\n" + snippet
			} else {
				excerpt = snippet
			}
		}
		updatedAt := item.PublishedAt
		if updatedAt.IsZero() {
			updatedAt = now
		}
		sources = append(sources, do.AISource{
			Path:      link,
			Line:      0,
			UpdatedAt: updatedAt,
			Excerpt:   excerpt,
		})
	}
	return sources
}

func normalizePublicWebURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" || host == "localhost" || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "", false
		}
	}
	parsed.Fragment = ""
	normalized := parsed.String()
	if len(normalized) > 512 {
		return "", false
	}
	return normalized, true
}

func compactWebText(raw string, maxRunes int) string {
	var builder strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) {
			builder.WriteByte(' ')
			continue
		}
		builder.WriteRune(r)
	}
	text := strings.Join(strings.Fields(builder.String()), " ")
	runes := []rune(text)
	if len(runes) > maxRunes {
		text = strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return text
}
