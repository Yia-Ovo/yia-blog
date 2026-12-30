package websearch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	ProviderDuckDuckGo = "duckduckgo"
	ProviderTavily     = "tavily"
	ProviderBrave      = "brave"

	defaultDDGHTMLEndpoint = "https://html.duckduckgo.com/html/"
	defaultDDGLiteEndpoint = "https://lite.duckduckgo.com/lite/"
	defaultTavilyEndpoint  = "https://api.tavily.com/search"
	defaultBraveEndpoint   = "https://api.search.brave.com/res/v1/web/search"

	defaultSearchTimeout    = 12 * time.Second
	defaultFetchTimeout     = 18 * time.Second
	defaultMaxResults       = 5
	maxAllowedResults       = 8
	maxQueryRunes           = 160
	maxSearchBodyBytes      = 512 << 10
	maxFetchBodyBytes       = 1536 << 10
	defaultFetchMaxChars    = 12000
	maxAllowedFetchMaxChars = 30000
	maxFetchRedirects       = 5
)

var (
	reSecret         = regexp.MustCompile(`(?i)(?:bearer\s+[a-z0-9._-]{12,}|sk-[a-z0-9_-]{12,}|(?:api[_-]?key|password|secret|token)\s*[:=]\s*["']?[a-z0-9._/-]{8,})`)
	reDDGHTMLAnchor  = regexp.MustCompile(`(?is)<a\b[^>]*class="[^"]*\bresult__a\b[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGHTMLSnippet = regexp.MustCompile(`(?is)<(?:a|div|span)\b[^>]*class="[^"]*\bresult__snippet\b[^"]*"[^>]*>(.*?)</(?:a|div|span)>`)
	reDDGLiteAnchor  = regexp.MustCompile(`(?is)<a\b[^>]*href="([^"]+)"[^>]*class="[^"]*\bresult-link\b[^"]*"[^>]*>(.*?)</a>|<a\b[^>]*class="[^"]*\bresult-link\b[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGLiteSnippet = regexp.MustCompile(`(?is)<td\b[^>]*class="[^"]*\bresult-snippet\b[^"]*"[^>]*>(.*?)</td>`)
	reHTMLComment    = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLTitle      = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	reStripBlocks    = regexp.MustCompile(`(?is)<(script|style|noscript|svg|iframe)\b[^>]*>.*?</(script|style|noscript|svg|iframe)>`)
	reBlockBreak     = regexp.MustCompile(`(?i)</?(?:p|div|section|article|main|header|footer|aside|nav|li|ul|ol|tr|td|th|table|h[1-6]|blockquote|pre|hr|br)\b[^>]*>`)
	reAnyTag         = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace     = regexp.MustCompile(`[ \t\f\v]+`)
	reMultiNewline   = regexp.MustCompile(`\n{3,}`)
)

// SearchResult 描述单条脱敏后的公开网页检索结果。
type SearchResult struct {
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Snippet     string    `json:"snippet,omitempty"`
	PublishedAt time.Time `json:"published_at,omitempty"`
}

// SearchOutput 为 web_search MCP 工具返回结构。
type SearchOutput struct {
	Provider   string         `json:"provider"`
	Query      string         `json:"query"`
	Results    []SearchResult `json:"results"`
	SearchedAt time.Time      `json:"searched_at"`
}

// FetchOutput 为 web_fetch MCP 工具返回结构。
type FetchOutput struct {
	URL        string    `json:"url"`
	FinalURL   string    `json:"final_url"`
	Title      string    `json:"title,omitempty"`
	Content    string    `json:"content"`
	Offset     int       `json:"offset"`
	TotalChars int       `json:"total_chars"`
	Truncated  bool      `json:"truncated"`
	FetchedAt  time.Time `json:"fetched_at"`
}

// Service 提供面向 MCP 的受控只读公开网页搜索与抓取能力。
type Service interface {
	Search(ctx context.Context, query string, maxResults int) (SearchOutput, error)
	Fetch(ctx context.Context, rawURL string, maxChars, offset int) (FetchOutput, error)
}

// Client 实现零密钥 DuckDuckGo（可选 Tavily/Brave）搜索与防 SSRF 的公开网页抓取。
type Client struct {
	provider            string
	apiKey              string
	searchClient        *http.Client
	fetchClient         *http.Client
	ddgHTMLEndpoint     string
	ddgLiteEndpoint     string
	tavilyEndpoint      string
	braveEndpoint       string
	allowPrivateForTest bool
}

// NewClient 从环境变量初始化只读联网客户端；未配置外部 API Key 时默认使用零密钥 DuckDuckGo。
func NewClient() *Client {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("YIA_AI_SEARCH_PROVIDER")))
	apiKey := strings.TrimSpace(os.Getenv("YIA_AI_SEARCH_API_KEY"))
	if provider == "" {
		provider = ProviderDuckDuckGo
	}
	if (provider == ProviderTavily || provider == ProviderBrave) && apiKey == "" {
		provider = ProviderDuckDuckGo
	}
	return newClient(provider, apiKey, false)
}

func newClient(provider, apiKey string, allowPrivateForTest bool) *Client {
	searchTransport := http.DefaultTransport.(*http.Transport).Clone()
	searchTransport.MaxConnsPerHost = 4
	searchTransport.ResponseHeaderTimeout = defaultSearchTimeout

	fetchTransport := http.DefaultTransport.(*http.Transport).Clone()
	fetchTransport.MaxConnsPerHost = 4
	fetchTransport.ResponseHeaderTimeout = defaultFetchTimeout
	if !allowPrivateForTest {
		dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
		fetchTransport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialPublicOnly(ctx, dialer, network, addr)
		}
	}

	c := &Client{
		provider:            provider,
		apiKey:              apiKey,
		ddgHTMLEndpoint:     defaultDDGHTMLEndpoint,
		ddgLiteEndpoint:     defaultDDGLiteEndpoint,
		tavilyEndpoint:      defaultTavilyEndpoint,
		braveEndpoint:       defaultBraveEndpoint,
		allowPrivateForTest: allowPrivateForTest,
		searchClient: &http.Client{
			Timeout:   defaultSearchTimeout,
			Transport: searchTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	c.fetchClient = &http.Client{
		Timeout:   defaultFetchTimeout,
		Transport: fetchTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxFetchRedirects {
				return errors.New("too many redirects")
			}
			if _, err := validatePublicURL(req.URL.String(), c.allowPrivateForTest); err != nil {
				return fmt.Errorf("blocked unsafe redirect: %w", err)
			}
			return nil
		},
	}
	return c
}

// Search 执行脱敏后的受控公开网页搜索。
func (c *Client) Search(ctx context.Context, rawQuery string, maxResults int) (SearchOutput, error) {
	query, err := SanitizeQuery(rawQuery)
	if err != nil {
		return SearchOutput{}, err
	}
	if maxResults <= 0 {
		maxResults = defaultMaxResults
	}
	if maxResults > maxAllowedResults {
		maxResults = maxAllowedResults
	}

	var raw []SearchResult
	usedProvider := c.provider
	switch c.provider {
	case ProviderTavily:
		raw, err = c.searchTavily(ctx, query, maxResults)
	case ProviderBrave:
		raw, err = c.searchBrave(ctx, query, maxResults)
	default:
		usedProvider = ProviderDuckDuckGo
		raw, err = c.searchDuckDuckGo(ctx, query, maxResults)
	}
	if err != nil {
		return SearchOutput{}, err
	}
	return SearchOutput{
		Provider:   usedProvider,
		Query:      query,
		Results:    normalizeResults(raw, maxResults, c.allowPrivateForTest),
		SearchedAt: time.Now().UTC(),
	}, nil
}

// Fetch 读取指定公网 HTTP/HTTPS 页面或纯文本/JSON，做防 SSRF 校验并输出清洗后的纯文本。
func (c *Client) Fetch(ctx context.Context, rawURL string, maxChars, offset int) (FetchOutput, error) {
	parsed, err := validatePublicURL(rawURL, c.allowPrivateForTest)
	if err != nil {
		return FetchOutput{}, err
	}
	if maxChars <= 0 {
		maxChars = defaultFetchMaxChars
	}
	if maxChars > maxAllowedFetchMaxChars {
		maxChars = maxAllowedFetchMaxChars
	}
	if offset < 0 {
		offset = 0
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return FetchOutput{}, fmt.Errorf("build fetch request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,application/json;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := c.fetchClient.Do(req)
	if err != nil {
		return FetchOutput{}, fmt.Errorf("fetch url failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return FetchOutput{}, fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
	}

	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !isAllowedContentType(contentType) {
		return FetchOutput{}, fmt.Errorf("unsupported content-type %q", contentType)
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBodyBytes+1))
	if err != nil {
		return FetchOutput{}, fmt.Errorf("read response body: %w", err)
	}
	bodyTruncated := false
	if len(rawBody) > maxFetchBodyBytes {
		rawBody = rawBody[:maxFetchBodyBytes]
		bodyTruncated = true
	}

	var title, text string
	if strings.Contains(contentType, "json") || strings.Contains(contentType, "text/plain") || strings.Contains(contentType, "markdown") {
		text = normalizePlainText(toValidUTF8(rawBody))
	} else {
		title, text = extractReadableHTML(toValidUTF8(rawBody))
	}

	runes := []rune(text)
	totalChars := len(runes)
	if offset > totalChars {
		offset = totalChars
	}
	end := offset + maxChars
	truncated := bodyTruncated
	if end < totalChars {
		truncated = true
	} else {
		end = totalChars
	}

	finalURL := parsed.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return FetchOutput{
		URL:        parsed.String(),
		FinalURL:   finalURL,
		Title:      title,
		Content:    string(runes[offset:end]),
		Offset:     offset,
		TotalChars: totalChars,
		Truncated:  truncated,
		FetchedAt:  time.Now().UTC(),
	}, nil
}

// SanitizeQuery 脱敏并截断搜索词，避免将凭据或超长文本外发给搜索引擎。
func SanitizeQuery(raw string) (string, error) {
	cleaned := reSecret.ReplaceAllString(raw, " ")
	var b strings.Builder
	for _, r := range cleaned {
		if unicode.IsControl(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	query := strings.Join(strings.Fields(b.String()), " ")
	if query == "" {
		return "", errors.New("search query is empty")
	}
	runes := []rune(query)
	if len(runes) > maxQueryRunes {
		query = strings.TrimSpace(string(runes[:maxQueryRunes]))
	}
	if query == "" {
		return "", errors.New("search query is empty")
	}
	return query, nil
}

func (c *Client) readSearchBounded(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxSearchBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSearchBodyBytes {
		return nil, errors.New("search response exceeded size limit")
	}
	return data, nil
}
