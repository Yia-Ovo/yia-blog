package service

import (
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestPrepareWebSearchQueryRedactsSecretsAndBoundsLength(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	query, err := s.PrepareWebSearchQuery("查一下 Go 1.25 发布日期\nBearer eyJhbGciOiJIUzI1NiJ9.secret sk-abcdef1234567890 api_key=my_secret_value_123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(query, "eyJ") || strings.Contains(query, "sk-abcdef") || strings.Contains(query, "my_secret_value") {
		t.Fatalf("secret leaked into search query: %q", query)
	}
	if !strings.Contains(query, "Go 1.25") {
		t.Fatalf("valid search terms lost: %q", query)
	}
	longQuery, err := s.PrepareWebSearchQuery(strings.Repeat("测", 300))
	if err != nil || len([]rune(longQuery)) != 200 {
		t.Fatalf("expected 200-rune bound, got len=%d err=%v", len([]rune(longQuery)), err)
	}
	if _, err := s.PrepareWebSearchQuery("   \n\t  "); err == nil {
		t.Fatal("empty query accepted")
	}
}

func TestNormalizeWebSearchResultsFiltersUnsafeURLsAndDeduplicates(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	results := []do.AIWebSearchResult{
		{Title: "Local", URL: "http://127.0.0.1:8081/secret", Snippet: "private"},
		{Title: "Private LAN", URL: "http://192.168.1.1/admin", Snippet: "lan"},
		{Title: "Script", URL: "javascript:alert(1)", Snippet: "xss"},
		{Title: "Go Release", URL: "https://go.dev/doc/devel/release#go1.25", Snippet: "Go 1.25 release notes."},
		{Title: "Go Release Dup", URL: "https://go.dev/doc/devel/release", Snippet: "Duplicate URL"},
		{Title: "With Creds", URL: "https://user:pass@example.com/a", Snippet: "creds"},
		{Title: "Official Announcement", URL: "https://example.org/news", Snippet: "Latest update"},
	}
	sources := s.NormalizeWebSearchResults(results, 5, now)
	if len(sources) != 2 {
		t.Fatalf("expected 2 clean sources, got %d: %+v", len(sources), sources)
	}
	if sources[0].Path != "https://go.dev/doc/devel/release" || sources[0].Line != 0 || !sources[0].UpdatedAt.Equal(now) {
		t.Fatalf("unexpected first source: %+v", sources[0])
	}
	if !strings.Contains(sources[0].Excerpt, "Go Release") || !strings.Contains(sources[0].Excerpt, "Go 1.25 release notes.") {
		t.Fatalf("unexpected excerpt: %q", sources[0].Excerpt)
	}
	if sources[1].Path != "https://example.org/news" {
		t.Fatalf("unexpected second source: %+v", sources[1])
	}
}
