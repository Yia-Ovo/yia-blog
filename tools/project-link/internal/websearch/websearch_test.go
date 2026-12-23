package websearch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchDuckDuckGoHTMLAndLiteFallback(t *testing.T) {
	htmlBody := `<html><body>
		<div class="result">
			<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fwww.gov.cn%2Fzhengce%2Fcontent.htm">网络安全法全文</a>
			<a class="result__snippet">中国政府网公开法规正文 &amp; 修订说明</a>
		</div>
		<div class="result">
			<a class="result__a" href="http://127.0.0.1/internal">内网屏蔽测试</a>
			<a class="result__snippet">should be filtered</a>
		</div>
	</body></html>`
	liteBody := `<html><body>
		<table>
			<tr><td><a href="https://flk.npc.gov.cn/detail.html" class="result-link">国家法律法规数据库</a></td></tr>
			<tr><td class="result-snippet">现行有效法律文本检索入口</td></tr>
		</table>
	</body></html>`

	htmlHits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			htmlHits++
			if htmlHits == 1 {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(htmlBody))
				return
			}
			w.WriteHeader(http.StatusTooManyRequests)
		case "/lite":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(liteBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	// allowPrivate=false 保证搜索结果里的 127.0.0.1 被严格过滤，即使搜索端点本身指向测试 httptest。
	c := newClient(ProviderDuckDuckGo, "", false)
	c.ddgHTMLEndpoint = ts.URL + "/html"
	c.ddgLiteEndpoint = ts.URL + "/lite"

	out, err := c.Search(context.Background(), "网络安全法 Bearer secret_token_123456", 5)
	if err != nil {
		t.Fatalf("Search HTML failed: %v", err)
	}
	if strings.Contains(out.Query, "secret_token") {
		t.Fatalf("expected secret stripped from query, got %q", out.Query)
	}
	if len(out.Results) != 1 || out.Results[0].URL != "https://www.gov.cn/zhengce/content.htm" {
		t.Fatalf("expected single clean gov.cn result, got %+v", out.Results)
	}
	if !strings.Contains(out.Results[0].Snippet, "&") {
		t.Fatalf("expected html entity decoded in snippet, got %q", out.Results[0].Snippet)
	}

	// 第二次触发 HTML 429 后自动降级 Lite。
	outLite, err := c.Search(context.Background(), "国家法律法规数据库", 5)
	if err != nil {
		t.Fatalf("Search Lite fallback failed: %v", err)
	}
	if len(outLite.Results) != 1 || outLite.Results[0].URL != "https://flk.npc.gov.cn/detail.html" {
		t.Fatalf("expected lite fallback result, got %+v", outLite.Results)
	}
}

func TestFetchRejectsNonPublicAndExtractsReadableHTMLWithPagination(t *testing.T) {
	// 生产默认客户端必须拒绝回环、内网、非 HTTP 协议与带凭据 URL。
	prod := NewClient()
	for _, bad := range []string{
		"http://127.0.0.1:8081/ping",
		"http://localhost/admin",
		"http://192.168.1.1/",
		"http://100.64.0.1/",
		"file:///C:/Windows/win.ini",
		"https://user:pass@example.com/",
	} {
		if _, err := prod.Fetch(context.Background(), bad, 1000, 0); err == nil {
			t.Fatalf("expected Fetch to reject unsafe URL %q", bad)
		}
	}

	// 使用内部测试客户端验证 HTML 提取、脚本剥离与分页 offset。
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/law":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><title>测试法规</title><style>body{color:red}</style></head>
				<body><script>alert("xss")</script><h1>第一条</h1><p>维护国家网络空间主权。</p><p>第二条 保障网络安全。</p></body></html>`))
		case "/bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte{0x00, 0x01, 0x02})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	testClient := newClient(ProviderDuckDuckGo, "", true)
	out, err := testClient.Fetch(context.Background(), ts.URL+"/law", 10, 0)
	if err != nil {
		t.Fatalf("Fetch HTML failed: %v", err)
	}
	if out.Title != "测试法规" {
		t.Fatalf("unexpected title: %q", out.Title)
	}
	if strings.Contains(out.Content, "alert") || strings.Contains(out.Content, "color:red") {
		t.Fatalf("script/style not stripped: %q", out.Content)
	}
	if !out.Truncated || out.TotalChars <= 10 {
		t.Fatalf("expected pagination truncation, got %+v", out)
	}
	page2, err := testClient.Fetch(context.Background(), ts.URL+"/law", 100, 10)
	if err != nil {
		t.Fatalf("Fetch page 2 failed: %v", err)
	}
	combined := out.Content + page2.Content
	if !strings.Contains(combined, "第一条") || !strings.Contains(combined, "第二条") {
		t.Fatalf("paginated text incomplete: %q", combined)
	}

	if _, err := testClient.Fetch(context.Background(), ts.URL+"/bin", 100, 0); err == nil {
		t.Fatal("expected binary content-type to be rejected")
	}
}
