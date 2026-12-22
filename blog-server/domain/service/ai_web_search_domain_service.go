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

var webSearchSecretPattern = regexp.MustCompile(`(?i)(?:bearer\s+[a-z0-9._-]{12,}|sk-[a-z0-9_-]{12,}|(?:api[_-]?key|password|secret|token)\s*[:=]\s*["']?[a-z0-9._/-]{8,})`)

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
