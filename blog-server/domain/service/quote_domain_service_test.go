package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestQuoteDomainServicePrepareDaily(t *testing.T) {
	s := NewQuoteDomainService()
	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)

	for _, tc := range []struct {
		name string
		in   string
		want string
	}{
		{name: "empty defaults to now", in: "", want: "2026-12-04"},
		{name: "spaces default to now", in: "   \t ", want: "2026-12-04"},
		{name: "valid date", in: "2026-05-01", want: "2026-05-01"},
		{name: "valid date with spaces", in: "  2024-02-29  ", want: "2024-02-29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.PrepareDaily(tc.in, now)
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.in, err)
			}
			if got.Date != tc.want {
				t.Fatalf("PrepareDaily(%q) = %q, want %q", tc.in, got.Date, tc.want)
			}
		})
	}

	for _, bad := range []string{
		"2026-2-5",
		"2026-02-29",
		"2026-02-30",
		"2026/12/04",
		"2026-12-04T00:00:00Z",
		"04-12-2026",
		"invalid",
		"+2026-12-04",
	} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			_, err := s.PrepareDaily(bad, now)
			if err == nil {
				t.Fatalf("expected error for invalid date %q", bad)
			}
			errno, ok := err.(common.Errno)
			if !ok || errno.Code != common.ParamErr.Code || errno.Msg != "日期格式无效" {
				t.Fatalf("unexpected error for %q: %#v", bad, err)
			}
		})
	}
}

func TestQuoteDomainServicePrepareRandom(t *testing.T) {
	s := NewQuoteDomainService()

	maxLenID := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "whitespace only", in: "   ", want: ""},
		{name: "valid chars", in: "  quote_01-AZ  ", want: "quote_01-AZ"},
		{name: "exact max length 64", in: maxLenID, want: maxLenID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.PrepareRandom(tc.in)
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.in, err)
			}
			if got.Exclude != tc.want {
				t.Fatalf("PrepareRandom(%q) = %q, want %q", tc.in, got.Exclude, tc.want)
			}
		})
	}

	for _, bad := range []string{
		strings.Repeat("a", 65),
		"quote 1",
		"quote/1",
		"quote?a=1",
		"../secret",
		"quote.1",
		"名言1",
		"quote\n1",
	} {
		t.Run("invalid", func(t *testing.T) {
			_, err := s.PrepareRandom(bad)
			if err == nil {
				t.Fatalf("expected error for invalid exclude %q", bad)
			}
			errno, ok := err.(common.Errno)
			if !ok || errno.Code != common.ParamErr.Code || errno.Msg != "exclude 参数无效" {
				t.Fatalf("unexpected error for %q: %#v", bad, err)
			}
		})
	}
}

func TestQuoteDomainServiceSanitizeQuote(t *testing.T) {
	s := NewQuoteDomainService()
	fetchedAt := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)

	if _, err := s.SanitizeQuote(nil); err == nil {
		t.Fatal("expected error for nil quote")
	}
	if _, err := s.SanitizeQuote(&do.QuoteDO{Text: "   \n\t "}); err == nil {
		t.Fatal("expected error for blank text")
	}
	if _, err := s.SanitizeQuote(&do.QuoteDO{Text: strings.Repeat("言", 501)}); err == nil {
		t.Fatal("expected error for text exceeding 500 runes")
	}
	if got, err := s.SanitizeQuote(&do.QuoteDO{Text: strings.Repeat("言", 500)}); err != nil || got.Lang != "zh-CN" {
		t.Fatalf("expected 500 runes text to pass with default lang, got %+v, err=%v", got, err)
	}

	raw := &do.QuoteDO{
		ID:        "  q-1  ",
		Text:      "  知行合一  ",
		Author:    "  王阳明  ",
		Source:    "  传习录  ",
		SourceURL: "  https://example.com/quote?id=1  ",
		Category:  "  philosophy  ",
		Lang:      "   ",
		FetchedAt: fetchedAt,
	}
	got, err := s.SanitizeQuote(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "q-1" || got.Text != "知行合一" || got.Author != "王阳明" ||
		got.Source != "传习录" || got.SourceURL != "https://example.com/quote?id=1" ||
		got.Category != "philosophy" || got.Lang != "zh-CN" || !got.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("unexpected sanitized quote: %+v", got)
	}
	if raw.Text != "  知行合一  " {
		t.Fatal("SanitizeQuote should not mutate caller input")
	}

	explicitLang, err := s.SanitizeQuote(&do.QuoteDO{Text: "Stay hungry", Lang: " en "})
	if err != nil || explicitLang.Lang != "en" {
		t.Fatalf("expected explicit lang preserved, got %+v, err=%v", explicitLang, err)
	}

	for _, validURL := range []string{
		"http://example.com/path",
		"https://example.com:8443/a/b?x=1#y",
		"HTTP://EXAMPLE.COM",
	} {
		res, err := s.SanitizeQuote(&do.QuoteDO{Text: "ok", SourceURL: validURL})
		if err != nil || res.SourceURL != validURL {
			t.Fatalf("expected valid SourceURL %q preserved, got %q (err=%v)", validURL, res.SourceURL, err)
		}
	}

	for _, badURL := range []string{
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"ftp://example.com/file",
		"file:///etc/passwd",
		"/relative/path",
		"https:///missing-host",
		"https://:8080/missing-hostname",
		"https://example.com/a\nb",
		"https://example.com/a\rb",
		"https://example.com/a\tb",
		"https://example.com/a\x00b",
		"https://example.com/a\x7fb",
	} {
		res, err := s.SanitizeQuote(&do.QuoteDO{Text: "ok", SourceURL: badURL})
		if err != nil {
			t.Fatalf("invalid SourceURL %q should clear field instead of failing: %v", badURL, err)
		}
		if res.SourceURL != "" {
			t.Fatalf("expected unsafe SourceURL %q cleared, got %q", badURL, res.SourceURL)
		}
	}
}
