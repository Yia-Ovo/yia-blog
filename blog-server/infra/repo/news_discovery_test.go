package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCreativeCardsRequireTheirOwnTitleDateAndLink(t *testing.T) {
	seed := `<nav><a href="/en/blog/no-date"><h3>Seedance navigation</h3></a></nav><a href="/en/blog/seedance"><h3>Introducing Seedance</h3><span>Jul 30, 2026</span></a><a href="/en/blog/seedance"><h3>Duplicate Seedance</h3><span>Jul 30, 2026</span></a><a href="https://evil.test/en/blog/a"><h3>Seedream</h3><span>Nov 9, 2026</span></a>`
	bfl := `<a href="/blog/flux"><article><h2>FLUX image model</h2><p>Official summary</p><time datetime="2026-11-01T00:00:00Z">November 1, 2026</time></article></a>`
	for id, body := range map[string]string{consts.NewsSourceSeed: seed, consts.NewsSourceBFL: bfl} {
		items, err := parseCreativeNews([]byte(body), id)
		if err != nil || len(items) != 1 || items[0].PublishedAt.IsZero() {
			t.Fatalf("%s: %+v %v", id, items, err)
		}
		if id == consts.NewsSourceSeed && items[0].Title != "Introducing Seedance" {
			t.Fatal(items)
		}
	}
	if _, err := parseCreativeNews([]byte(`<a href="/en/blog/no-date"><h3>Seedance</h3></a>`), consts.NewsSourceSeed); err == nil {
		t.Fatal("invented date")
	}
}

func TestGitHubProjectsParseStatsAndRejectIncompleteOrPrivate(t *testing.T) {
	raw := `{"incomplete_results":false,"items":[{"full_name":"acme/agent","html_url":"https://github.com/acme/agent","description":"<b>An agent</b>","language":"Go","stargazers_count":1200,"pushed_at":"2026-11-30T00:00:00Z"},{"full_name":"acme/private","html_url":"https://github.com/acme/private","private":true,"pushed_at":"2026-11-30T00:00:00Z"},{"full_name":"acme/wrong","html_url":"https://evil.test/acme/wrong","pushed_at":"2026-11-30T00:00:00Z"}]}`
	items, err := parseGitHubProjects([]byte(raw))
	if err != nil || len(items) != 1 || items[0].Project.Stars != 1200 || items[0].Project.Language != "Go" || items[0].Summary != "An agent" {
		t.Fatal(items, err)
	}
	if _, err := parseGitHubProjects([]byte(strings.Replace(raw, `"incomplete_results":false`, `"incomplete_results":true`, 1))); err == nil {
		t.Fatal("partial search replaced complete snapshot")
	}
	if _, err := parseGitHubProjects([]byte(`{"message":"rate limit exceeded"}`)); err == nil {
		t.Fatal("rate limit message accepted")
	}
}

func TestGitHubFixedSearchAndHTTPBoundary(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	endpoint, ok := newsGitHubEndpoint(consts.NewsSourceGitHubNew, now)
	parsed, _ := url.Parse(endpoint)
	if !ok || parsed.Host != "api.github.com" || !strings.Contains(parsed.Query().Get("q"), "created:>=2026-09-02") || parsed.Query().Get("sort") != "stars" {
		t.Fatal(endpoint)
	}
	r := NewNewsHTTPRepo()
	r.client.Transport = newsRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" || req.URL.Path != "/search/repositories" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Fatal("unexpected request", req.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"items":[{"full_name":"acme/agent","html_url":"https://github.com/acme/agent","stargazers_count":123,"pushed_at":"2026-11-30T00:00:00Z"}]}`))}, nil
	})
	if _, err := r.Fetch(context.Background(), do.NewsSource{ID: consts.NewsSourceGitHubAI, FeedURL: consts.NewsGitHubSearch}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Fetch(context.Background(), do.NewsSource{ID: consts.NewsSourceGitHubAI, FeedURL: "https://evil.test"}); err == nil {
		t.Fatal("arbitrary endpoint accepted")
	}
}
