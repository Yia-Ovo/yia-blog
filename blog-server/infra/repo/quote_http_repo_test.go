package repo

import (
	"blog-server/common/consts"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuoteHTTPRepoFetchDailySuccess(t *testing.T) {
	var gotPath, gotDate, gotToken, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotDate = r.URL.Query().Get("date")
		gotToken = r.Header.Get(consts.QuoteHeaderInternalToken)
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{
			"id":"q-daily-1",
			"text":"保持热爱，奔赴山海",
			"author":"佚名",
			"source":"随笔",
			"source_url":"https://example.com/q/1",
			"category":"life",
			"lang":"zh-CN",
			"fetched_at":"2026-12-04T08:30:00Z"
		}`))
	}))
	defer srv.Close()

	r := NewQuoteHTTPRepoWithClient(srv.URL+"/", "secret-token", srv.Client())
	quote, err := r.FetchDaily(context.Background(), "2026-12-04")
	if err != nil {
		t.Fatalf("FetchDaily failed: %v", err)
	}
	if gotPath != "/api/v1/quotes/daily" || gotDate != "2026-12-04" || gotToken != "secret-token" || gotAccept != "application/json" {
		t.Fatalf("unexpected request: path=%q date=%q token=%q accept=%q", gotPath, gotDate, gotToken, gotAccept)
	}
	wantTime := time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)
	if quote.ID != "q-daily-1" || quote.Text != "保持热爱，奔赴山海" || quote.Author != "佚名" ||
		quote.Source != "随笔" || quote.SourceURL != "https://example.com/q/1" ||
		quote.Category != "life" || quote.Lang != "zh-CN" || !quote.FetchedAt.Equal(wantTime) {
		t.Fatalf("unexpected quote: %+v", quote)
	}
}

func TestQuoteHTTPRepoFetchRandomEncodingAndOptionalToken(t *testing.T) {
	var gotPath, gotRawQuery string
	var hasTokenHeader bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		_, hasTokenHeader = r.Header[http.CanonicalHeaderKey(consts.QuoteHeaderInternalToken)]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"q-2","text":"hello","fetched_at":"not-rfc3339"}`))
	}))
	defer srv.Close()

	r := NewQuoteHTTPRepo(srv.URL, "", time.Second)
	quote, err := r.FetchRandom(context.Background(), "a+b&c")
	if err != nil {
		t.Fatalf("FetchRandom failed: %v", err)
	}
	if gotPath != "/api/v1/quotes/random" || gotRawQuery != "exclude=a%2Bb%26c" {
		t.Fatalf("unexpected request path=%q rawQuery=%q", gotPath, gotRawQuery)
	}
	if hasTokenHeader {
		t.Fatal("X-Internal-Token should not be sent when internalToken is empty")
	}
	if !quote.FetchedAt.IsZero() {
		t.Fatalf("unparseable fetched_at should leave zero time, got %v", quote.FetchedAt)
	}

	// Empty exclude omits query string and empty fetched_at leaves zero time.
	quote2, err := r.FetchRandom(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchRandom empty exclude failed: %v", err)
	}
	if gotRawQuery != "" || !quote2.FetchedAt.IsZero() {
		t.Fatalf("unexpected empty exclude result: rawQuery=%q fetchedAt=%v", gotRawQuery, quote2.FetchedAt)
	}
}

func TestQuoteHTTPRepoRejectsRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"q","text":"redirected"}`))
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api/v1/quotes/daily", http.StatusFound)
	}))
	defer origin.Close()

	for _, tc := range []struct {
		name string
		repo *QuoteHTTPRepo
	}{
		{name: "default_client", repo: NewQuoteHTTPRepo(origin.URL, "secret-token", time.Second)},
		{name: "custom_client", repo: NewQuoteHTTPRepoWithClient(origin.URL, "secret-token", origin.Client())},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.repo.FetchDaily(context.Background(), "2026-12-04"); err == nil {
				t.Fatal("expected redirect to be rejected")
			}
		})
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target should never be hit, got %d hits", targetHits.Load())
	}
}

func TestQuoteHTTPRepoRejectsBadStatusContentTypeOversizedAndInvalidJSON(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		contentType string
		body        string
	}{
		{name: "status_401", status: http.StatusUnauthorized, contentType: "application/json", body: `{"error":"secret"}`},
		{name: "status_429", status: http.StatusTooManyRequests, contentType: "application/json", body: `{}`},
		{name: "status_500", status: http.StatusInternalServerError, contentType: "application/json", body: `{}`},
		{name: "wrong_content_type", status: http.StatusOK, contentType: "text/plain", body: `{"text":"ok"}`},
		{name: "missing_content_type", status: http.StatusOK, contentType: "", body: `{"text":"ok"}`},
		{name: "oversized_body", status: http.StatusOK, contentType: "application/json", body: `{"text":"` + strings.Repeat("a", consts.QuoteMaxResponseBytes) + `"}`},
		{name: "invalid_json", status: http.StatusOK, contentType: "application/json", body: `{"text":`},
		{name: "trailing_json", status: http.StatusOK, contentType: "application/json", body: `{}{}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.contentType != "" {
					w.Header().Set("Content-Type", tc.contentType)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			r := NewQuoteHTTPRepoWithClient(srv.URL, "top-secret-token", srv.Client())
			_, err := r.FetchDaily(context.Background(), "2026-12-04")
			if err == nil {
				t.Fatalf("expected error for case %s", tc.name)
			}
			if !errors.Is(err, errQuoteProvider) {
				t.Fatalf("expected errQuoteProvider wrapper, got %v", err)
			}
			if strings.Contains(err.Error(), "top-secret-token") || strings.Contains(err.Error(), srv.URL) {
				t.Fatalf("error leaked sensitive details: %v", err)
			}
		})
	}
}

func TestQuoteHTTPRepoHonorsContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	r := NewQuoteHTTPRepoWithClient(srv.URL, "", srv.Client())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := r.FetchRandom(ctx, ""); err == nil {
		t.Fatal("expected canceled context to fail")
	}
}
