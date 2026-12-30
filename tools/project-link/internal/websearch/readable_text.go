package websearch

import (
	"html"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func extractReadableHTML(raw string) (string, string) {
	title := ""
	if m := reHTMLTitle.FindStringSubmatch(raw); len(m) > 1 {
		title = compactText(stripHTMLInline(m[1]), 160)
	}
	cleaned := reHTMLComment.ReplaceAllString(raw, " ")
	cleaned = reStripBlocks.ReplaceAllString(cleaned, "\n")
	cleaned = reBlockBreak.ReplaceAllString(cleaned, "\n")
	cleaned = reAnyTag.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)
	return title, normalizePlainText(cleaned)
}

func stripHTMLInline(raw string) string {
	return compactText(html.UnescapeString(reAnyTag.ReplaceAllString(raw, " ")), 600)
}

func normalizePlainText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(reMultiSpace.ReplaceAllString(line, " "))
		if line == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		out = append(out, line)
	}
	text := strings.TrimSpace(strings.Join(out, "\n"))
	return reMultiNewline.ReplaceAllString(text, "\n\n")
}

func compactText(raw string, maxRunes int) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(text)
	if len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return text
}

func toValidUTF8(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	return strings.ToValidUTF8(string(raw), "")
}

func parseDate(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02", time.RFC1123, time.RFC1123Z} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}
