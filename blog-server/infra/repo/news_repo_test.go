package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNewsRSSAndAtomParse(t *testing.T) {
	rss := `<rss><channel><item><title><![CDATA[A &amp; B]]></title><link>https://openai.com/index/a</link><description><![CDATA[<p>Hello <b>world</b></p><script>bad()</script><img src="https://evil.test">]]></description><pubDate>Tue, 24 Nov 2026 13:00:00 GMT</pubDate><category>API</category></item></channel></rss>`
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>v3.0</title><link rel="self" href="https://wrong.test"/><link rel="alternate" href="https://github.com/openai/openai-python/releases/tag/v3.0"/><updated>2026-11-24T13:00:00Z</updated><content type="html">&lt;p&gt;Fix &amp;amp; improve&lt;/p&gt;</content></entry></feed>`
	for _, raw := range []string{rss, atom} {
		items, err := parseNewsFeed([]byte(raw))
		if err != nil || len(items) != 1 || items[0].PublishedAt.IsZero() {
			t.Fatalf("parse failed: %+v %v", items, err)
		}
		if strings.Contains(items[0].Summary, "<") || strings.Contains(items[0].Summary, "bad") {
			t.Fatal(items[0].Summary)
		}
	}
	items, _ := parseNewsFeed([]byte(rss))
	if items[0].Title != "A & B" || items[0].Summary != "Hello world" || items[0].Categories[0] != "API" {
		t.Fatalf("bad RSS content: %+v", items)
	}
	items, _ = parseNewsFeed([]byte(atom))
	if items[0].Summary != "Fix & improve" || strings.Contains(items[0].URL, "wrong") {
		t.Fatalf("bad Atom content: %+v", items)
	}
	for _, raw := range []string{`<html>bad</html>`, `<rss><channel>`, `<feed/>`, `<feed/><feed/>`, `<!DOCTYPE rss [<!ENTITY x SYSTEM "file:///secret">]><rss><channel><item><title>&x;</title></item></channel></rss>`} {
		if _, err := parseNewsFeed([]byte(raw)); err == nil {
			t.Fatal("invalid XML accepted", raw)
		}
	}
}

type newsRoundTrip func(*http.Request) (*http.Response, error)

func (f newsRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestNewsHTTPBoundaries(t *testing.T) {
	source := do.NewsSource{ID: consts.NewsSourceGo, FeedURL: consts.NewsGoFeed}
	good := `<feed><entry><title>Go</title><link href="https://go.dev/blog/a"/><updated>2026-11-24T13:00:00Z</updated></entry></feed>`
	cases := []struct {
		name, contentType, body string
		status                  int
		ok                      bool
	}{
		{"valid", "application/atom+xml", good, 200, true}, {"HTML", "text/html", good, 200, false},
		{"large", "application/xml", strings.Repeat("x", consts.NewsMaxFeedBytes+1), 200, false},
		{"upstream", "application/xml", good, 503, false}, {"redirect", "application/xml", "", 302, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewNewsHTTPRepo()
			r.client.Transport = newsRoundTrip(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != consts.NewsGoFeed || request.Header.Get("Cookie") != "" {
					t.Fatal("unexpected request")
				}
				return &http.Response{StatusCode: c.status, Header: http.Header{"Content-Type": []string{c.contentType}}, Body: io.NopCloser(strings.NewReader(c.body)), Request: request}, nil
			})
			_, err := r.Fetch(context.Background(), source)
			if (err == nil) != c.ok {
				t.Fatalf("err=%v", err)
			}
		})
	}
	r := NewNewsHTTPRepo()
	source.FeedURL = "https://127.0.0.1/feed"
	if _, err := r.Fetch(context.Background(), source); err == nil {
		t.Fatal("arbitrary feed accepted")
	}
	if r.client.CheckRedirect(&http.Request{}, nil) == nil {
		t.Fatal("redirects allowed")
	}
}
func TestNewsFileRoundTripAndCancellation(t *testing.T) {
	repo := NewNewsFileRepo(t.TempDir())
	ctx := context.Background()
	empty, err := repo.Load(ctx)
	if err != nil || empty.Version != 0 {
		t.Fatal(err)
	}
	first := do.NewsSnapshot{Version: 1, CheckedAt: time.Now().UTC(), Items: []do.NewsItem{{Title: "old"}}}
	if err := repo.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	first.Items[0].Title = "new"
	if err := repo.Save(ctx, first); err != nil {
		t.Fatal("atomic replacement failed", err)
	}
	read, err := repo.Load(ctx)
	if err != nil || read.Items[0].Title != "new" {
		t.Fatal(read, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if repo.Save(cancelled, do.NewsSnapshot{}) == nil {
		t.Fatal("cancelled write accepted")
	}
	read, err = repo.Load(ctx)
	if err != nil || read.Items[0].Title != "new" {
		t.Fatal("cancelled write replaced data")
	}
}

func TestNewsYouTubeMediaDescription(t *testing.T) {
	raw := `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/"><entry><title>How to build coding agents</title><link rel="alternate" href="https://www.youtube.com/watch?v=S01Brt-Svdw"/><published>2026-12-01T00:00:00Z</published><media:group><media:description>Build an agent with the API.</media:description></media:group></entry></feed>`
	items, err := parseNewsFeed([]byte(raw))
	if err != nil || len(items) != 1 || items[0].Summary != "Build an agent with the API." || items[0].URL != "https://www.youtube.com/watch?v=S01Brt-Svdw" {
		t.Fatalf("bad video: %+v %v", items, err)
	}
}

func TestNewsAnthropicLeafCardsAndDates(t *testing.T) {
	raw := `<article><h1>News</h1><article><header><p>Announcements</p><time>Sep 22, 2026</time></header><a href="/claude-opus-5-5"><h3>Introducing Claude Opus 5.5</h3></a><p>A new Claude model for complex coding and reasoning work.</p></article><article><header><time datetime="2026-11-01">Nov 1, 2026</time></header><a href="/news/ipo-close"><h3>Anthropic initial public offering</h3></a></article></article>`
	items, err := parseAnthropicNews([]byte(raw))
	if err != nil || len(items) != 2 {
		t.Fatalf("bad leaf parsing: %+v %v", items, err)
	}
	if items[0].Title != "Introducing Claude Opus 5.5" || items[0].URL != "https://www.anthropic.com/claude-opus-5-5" || items[0].PublishedAt.Format("2006-01-02") != "2026-09-22" || !strings.Contains(items[0].Summary, "complex coding") {
		t.Fatal(items[0])
	}
	if _, err := parseAnthropicNews([]byte(`<html><nav>Claude Opus</nav></html>`)); err == nil {
		t.Fatal("navigation treated as news")
	}
	if !anthropicDate("Nov 9").IsZero() {
		t.Fatal("missing year was guessed")
	}
}
