package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNewsNormalizeAndScope(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	source := s.Sources()[0]
	entries := []do.NewsFeedEntry{
		{Title: "Latest Go", URL: "https://go.dev/blog/latest?utm_source=test#part", Summary: strings.Repeat("长", 400), PublishedAt: now},
		{Title: "Duplicate", URL: "https://go.dev/blog/latest", PublishedAt: now},
		{Title: "Unsafe", URL: "https://go.dev.evil/blog/a", PublishedAt: now},
		{Title: "Unsafe", URL: "javascript:alert(1)", PublishedAt: now},
		{Title: "Unsafe", URL: "https://go.dev/blog/%2e%2e/private", PublishedAt: now},
		{Title: "Future", URL: "https://go.dev/blog/future", PublishedAt: now.Add(48 * time.Hour)},
		{Title: "Older", URL: "https://go.dev/blog/older", PublishedAt: now.Add(-time.Hour)},
	}
	got := s.Normalize(source, entries, now)
	if len(got) != 2 || got[0].URL != "https://go.dev/blog/latest" || len([]rune(got[0].Summary)) != consts.NewsMaxSummaryRunes {
		t.Fatalf("incorrect normalized items: %+v", got)
	}
	source.FeedURL = "https://evil.test/feed"
	if len(s.Normalize(source, entries, now)) != 0 {
		t.Fatal("untrusted source accepted")
	}
}
func TestNewsTechnicalClassification(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	source := s.Sources()[1]
	cases := []struct {
		title      string
		categories []string
		accepted   bool
	}{
		{"New API", []string{"API"}, true}, {"Compiler infrastructure", []string{"Engineering"}, true},
		{"GPT models", []string{"Product"}, true}, {"Protein design", []string{"Science"}, true},
		{"Partnership with a company", []string{"Research"}, false},
		{"Codex sales story", nil, false}, {"Election coverage", []string{"Product"}, false},
		{"GPT launch", []string{"Company", "Product"}, false},
	}
	for i, c := range cases {
		t.Run(c.title, func(t *testing.T) {
			got := s.Normalize(source, []do.NewsFeedEntry{{Title: c.title, Categories: c.categories, URL: fmt.Sprintf("https://openai.com/index/%d", i), PublishedAt: now}}, now)
			if (len(got) > 0) != c.accepted {
				t.Fatalf("accepted=%v", len(got) > 0)
			}
		})
	}
}
func TestNewsBoundedPaginationAndSnapshot(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	entries := []do.NewsFeedEntry{}
	for i := 0; i < 50; i++ {
		entries = append(entries, do.NewsFeedEntry{Title: fmt.Sprint(i), URL: fmt.Sprintf("https://go.dev/blog/%d", i), PublishedAt: now.Add(-time.Duration(i) * time.Hour)})
	}
	items := s.Normalize(s.Sources()[0], entries, now)
	if len(items) != 30 {
		t.Fatal(len(items))
	}
	snapshot := do.NewsSnapshot{Version: 1, Items: items}
	for _, src := range s.Sources() {
		snapshot.Sources = append(snapshot.Sources, do.NewsSourceState{ID: src.ID})
	}
	if !s.ValidateSnapshot(snapshot) {
		t.Fatal("valid snapshot rejected")
	}
	page, err := s.Page(snapshot, "go", 2)
	if err != nil || page.Total != 30 || page.Pages != 2 || len(page.Items) != 15 || page.Items[0].Title != "15" {
		t.Fatalf("bad page: %+v %v", page, err)
	}
	for _, topic := range []string{"https://evil.test", "unknown"} {
		if _, err := s.Page(snapshot, topic, 1); err == nil {
			t.Fatal("bad topic accepted")
		}
	}
	snapshot.Items[0].URL = "https://evil.test/"
	if s.ValidateSnapshot(snapshot) {
		t.Fatal("invalid persisted URL accepted")
	}
}

func TestNewsNewSourceScopeAndVideoLinks(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	cases := []struct {
		id, url string
		valid   bool
	}{
		{consts.NewsSourceGitHub, "https://github.blog/engineering/architecture/storage/", true},
		{consts.NewsSourceGitHub, "https://github.blog/news-insights/company/", false},
		{consts.NewsSourceKubernetes, "https://kubernetes.io/blog/2026/12/01/release/", true},
		{consts.NewsSourceCloudflare, "https://blog.cloudflare.com/engineering/", true},
		{consts.NewsSourceCloudflare, "https://blog.cloudflare.com.evil/article/", false},
		{consts.NewsSourceYouTube, "https://www.youtube.com/watch?v=S01Brt-Svdw&utm_source=test", true},
		{consts.NewsSourceYouTube, "https://www.youtube.com/watch?v=short", false},
		{consts.NewsSourceYouTube, "https://www.youtube.com/watch?v=S01Brt-Svdw&v=C6DENY3rgqg", false},
		{consts.NewsSourceYouTube, "https://www.youtube.com.evil/watch?v=S01Brt-Svdw", false},
		{consts.NewsSourceYouTube, "https://www.youtube.com/redirect?v=S01Brt-Svdw", false},
	}
	for _, c := range cases {
		_, ok := NewsArticleURL(c.id, c.url)
		if ok != c.valid {
			t.Fatalf("%s accepted=%v", c.url, ok)
		}
	}
	for _, source := range s.Sources() {
		if source.ID == consts.NewsSourceYouTube {
			good := do.NewsFeedEntry{Title: "How to build coding agents", URL: "https://www.youtube.com/watch?v=S01Brt-Svdw&utm_source=test", PublishedAt: now}
			got := s.Normalize(source, []do.NewsFeedEntry{good}, now)
			if len(got) != 1 || got[0].URL != "https://www.youtube.com/watch?v=S01Brt-Svdw" {
				t.Fatal("video query lost", got)
			}
			good.Title = "4 years of ChatGPT"
			if len(s.Normalize(source, []do.NewsFeedEntry{good}, now)) != 0 {
				t.Fatal("anniversary video included")
			}
		}
		if source.ID == consts.NewsSourceCloudflare {
			entry := do.NewsFeedEntry{Title: "Performance", URL: "https://blog.cloudflare.com/performance/", PublishedAt: now, Categories: []string{"Engineering"}}
			if len(s.Normalize(source, []do.NewsFeedEntry{entry}, now)) != 1 {
				t.Fatal("engineering rejected")
			}
			entry.Categories = append(entry.Categories, "Athenian Project")
			if len(s.Normalize(source, []do.NewsFeedEntry{entry}, now)) != 0 {
				t.Fatal("nontechnical category allowed")
			}
		}
	}
}
func TestNewsRestoreFourSourceSnapshot(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now().UTC()
	old := do.NewsSnapshot{Version: 1, CheckedAt: now}
	for _, source := range s.Sources()[:4] {
		old.Sources = append(old.Sources, do.NewsSourceState{ID: source.ID, Available: true, LastSuccess: now})
	}
	old.Items = s.Normalize(s.Sources()[0], []do.NewsFeedEntry{{Title: "Existing", URL: "https://go.dev/blog/existing", PublishedAt: now}}, now)
	restored, ok := s.RestoreSnapshot(old)
	if !ok || len(restored.Sources) != len(s.Sources()) || len(restored.Items) != 1 || restored.Sources[0].LastSuccess != now || restored.Items[0].ID != old.Items[0].ID {
		t.Fatalf("old content lost: %+v %v", restored, ok)
	}
	page, err := s.Page(restored, "engineering", 1)
	if err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	old.Sources = append(old.Sources, old.Sources[0])
	if _, ok := s.RestoreSnapshot(old); ok {
		t.Fatal("duplicate states accepted")
	}
}

func TestNewsFocusKeepsModelsToolsAndTutorials(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	snapshot := do.NewsSnapshot{Version: 1}
	examples := map[string]do.NewsFeedEntry{
		consts.NewsSourceDeepMind:    {Title: "Introducing Gemini 4 Neon", URL: "https://deepmind.google/blog/gemini-4-neon/", PublishedAt: now.Add(-time.Hour)},
		consts.NewsSourceAntigravity: {Title: "Bringing MCP Apps to Antigravity", URL: "https://antigravity.google/blog/mcp-apps-in-antigravity", PublishedAt: now},
		consts.NewsSourceGoogleVideo: {Title: "5 developer tips for working with Gemini 4", URL: "https://www.youtube.com/watch?v=WN5O4vWCa54", PublishedAt: now},
		consts.NewsSourcePython:      {Title: "v9.0.0", URL: "https://github.com/openai/openai-python/releases/tag/v9.0.0", PublishedAt: now},
	}
	for _, src := range s.Sources() {
		snapshot.Sources = append(snapshot.Sources, do.NewsSourceState{ID: src.ID})
		if entry, ok := examples[src.ID]; ok {
			snapshot.Items = append(snapshot.Items, s.Normalize(src, []do.NewsFeedEntry{entry}, now)...)
		}
	}
	all, err := s.Page(snapshot, "", 1)
	if err != nil || all.Total != 4 {
		t.Fatal(all, err)
	}
	focus, err := s.Page(snapshot, "", 1, consts.NewsViewFocus)
	if err != nil || focus.Total != 3 {
		t.Fatal(focus, err)
	}
	for i, kind := range []string{consts.NewsKindModel, consts.NewsKindTool, consts.NewsKindTutorial} {
		if s.DiscoveryKind(focus.Items[i]) != kind {
			t.Fatal("missing discovery category", focus)
		}
	}
	if focus.Items[0].Title != "Introducing Gemini 4 Neon" {
		t.Fatal("specific model not selected")
	}
	if _, err := s.Page(snapshot, "", 1, "unknown"); err == nil {
		t.Fatal("invalid view accepted")
	}
	for _, id := range []string{consts.NewsSourceYouTube, consts.NewsSourceGoogleVideo} {
		if u, ok := NewsArticleURL(id, "https://www.youtube.com/watch?v=WN5O4vWCa54"); !ok || u == "" {
			t.Fatal("video link rejected", id)
		}
	}
}

func TestNewsFocusDoesNotPinExpiredModel(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	items := []do.NewsItem{{ID: "new", SourceID: consts.NewsSourceDeepMind, Title: "Introducing Gemini 5", PublishedAt: now}, {ID: "old", SourceID: consts.NewsSourceDeepMind, Title: "Introducing Gemini 4 Neon", PublishedAt: now.Add(-100 * 24 * time.Hour)}}
	ordered := s.focusOrder(items, now)
	if ordered[0].ID != "new" {
		t.Fatal("expired model pinned over new release")
	}
}

func TestNewsBroadSourcesAndNeutralRanking(t *testing.T) {
	s := NewNewsDomainService()
	now := time.Now()
	snapshot := do.NewsSnapshot{Version: 1, CheckedAt: now}
	for _, src := range s.Sources() {
		snapshot.Sources = append(snapshot.Sources, do.NewsSourceState{ID: src.ID})
		var entries []do.NewsFeedEntry
		if src.ID == consts.NewsSourceAnthropic {
			entries = []do.NewsFeedEntry{{Title: "Introducing Claude Opus 5.5", URL: "https://www.anthropic.com/claude-opus-5-5", PublishedAt: now}, {Title: "Initial public offering", URL: "https://www.anthropic.com/news/ipo-close", PublishedAt: now}}
		}
		if src.ID == consts.NewsSourceDeepMind {
			entries = []do.NewsFeedEntry{{Title: "Introducing Gemini 4 Neon", URL: "https://deepmind.google/blog/introducing-gemini-4-neon/", PublishedAt: now.Add(-time.Hour)}}
		}
		if src.ID == consts.NewsSourceHuggingFace {
			entries = []do.NewsFeedEntry{{Title: "Introducing an open model", URL: "https://huggingface.co/blog/open-model", PublishedAt: now.Add(-2 * time.Hour)}}
		}
		snapshot.Items = append(snapshot.Items, s.Normalize(src, entries, now)...)
	}
	if len(snapshot.Items) != 3 {
		t.Fatal("business article retained", snapshot.Items)
	}
	all, err := s.Page(snapshot, "", 1, consts.NewsViewFocus)
	if err != nil || all.Items[0].SourceID != consts.NewsSourceAnthropic {
		t.Fatalf("brand-biased ranking: %+v %v", all, err)
	}
	claude, err := s.Page(snapshot, "", 1, consts.NewsViewFocus, consts.NewsFamilyClaude)
	if err != nil || claude.Total != 1 || claude.Items[0].SourceID != consts.NewsSourceAnthropic {
		t.Fatal(claude, err)
	}
	if _, err := s.Page(snapshot, "", 1, consts.NewsViewFocus, "bad"); err == nil {
		t.Fatal("invalid source direction")
	}
	if _, ok := NewsArticleURL(consts.NewsSourceAnthropic, "https://www.anthropic.com.evil/claude-opus-5-5"); ok {
		t.Fatal("spoofed source")
	}
}
