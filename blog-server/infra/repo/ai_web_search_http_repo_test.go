package repo

import (
	"blog-server/common/consts"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAIWebSearchHTTPRepoDuckDuckGoHTMLAndLiteFallback(t *testing.T) {
	htmlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.FormValue("q") != "go 1.25" {
			t.Fatalf("unexpected request: method=%s q=%q", r.Method, r.FormValue("q"))
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>
			<div class="result result--ad"><a class="result__a" href="https://ad.example">Ad</a></div>
			<div class="result"><a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2Fgo1.25&amp;rut=1">Go 1.25 Release Notes</a><a class="result__snippet">Official Go 1.25 notes.</a></div>
			<div class="result"><a class="result__a" href="https://pkg.go.dev/std">Standard Library</a><div class="result__snippet">Go standard library docs.</div></div>
		</body></html>`))
	}))
	defer htmlServer.Close()

	client := NewAIWebSearchHTTPRepo(consts.AIWebSearchProviderDuckDuckGo, "")
	client.ddgHTMLEndpoint = htmlServer.URL
	results, err := client.Search(context.Background(), "go 1.25", 5)
	if err != nil || len(results) != 2 {
		t.Fatalf("expected 2 HTML results, got %+v err=%v", results, err)
	}
	if results[0].URL != "https://go.dev/doc/go1.25" || results[0].Title != "Go 1.25 Release Notes" || results[0].Snippet != "Official Go 1.25 notes." {
		t.Fatalf("unexpected first result: %+v", results[0])
	}

	// HTML 端点返回 503 时回退到 Lite 端点。
	failingHTML := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failingHTML.Close()
	liteServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<table><tr><td><a class="result-link" href="/l/?uddg=https%3A%2F%2Fexample.org%2Flite">Lite Title</a></td></tr><tr><td class="result-snippet">Lite snippet text.</td></tr></table>`))
	}))
	defer liteServer.Close()
	client.ddgHTMLEndpoint = failingHTML.URL
	client.ddgLiteEndpoint = liteServer.URL
	results, err = client.Search(context.Background(), "go 1.25", 5)
	if err != nil || len(results) != 1 || results[0].URL != "https://example.org/lite" || results[0].Snippet != "Lite snippet text." {
		t.Fatalf("expected lite fallback result, got %+v err=%v", results, err)
	}
}

func TestAIWebSearchHTTPRepoTavilyAndBrave(t *testing.T) {
	tavilyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tavily-secret" {
			t.Fatalf("missing Tavily auth header")
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["query"] != "latest go" {
			t.Fatalf("unexpected tavily payload: %v err=%v", req, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Tavily Result","url":"https://go.dev/blog","content":"Go blog update","published_date":"2026-12-20"}]}`))
	}))
	defer tavilyServer.Close()

	tavily := NewAIWebSearchHTTPRepo(consts.AIWebSearchProviderTavily, "tavily-secret")
	tavily.tavilyEndpoint = tavilyServer.URL
	results, err := tavily.Search(context.Background(), "latest go", 3)
	if err != nil || len(results) != 1 || results[0].URL != "https://go.dev/blog" || results[0].Title != "Tavily Result" {
		t.Fatalf("unexpected tavily results: %+v err=%v", results, err)
	}

	braveServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Subscription-Token") != "brave-secret" || r.URL.Query().Get("q") != "latest go" {
			t.Fatalf("unexpected brave request: header=%q query=%q", r.Header.Get("X-Subscription-Token"), r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web":{"results":[{"title":"Brave Result","url":"https://brave.example/go","description":"Brave snippet"}]}}`))
	}))
	defer braveServer.Close()

	brave := NewAIWebSearchHTTPRepo(consts.AIWebSearchProviderBrave, "brave-secret")
	brave.braveEndpoint = braveServer.URL
	results, err = brave.Search(context.Background(), "latest go", 3)
	if err != nil || len(results) != 1 || results[0].URL != "https://brave.example/go" || results[0].Snippet != "Brave snippet" {
		t.Fatalf("unexpected brave results: %+v err=%v", results, err)
	}
}
