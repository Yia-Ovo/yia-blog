package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

func (c *Client) searchTavily(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	payload, err := json.Marshal(map[string]any{
		"query":        query,
		"search_depth": "basic",
		"max_results":  maxResults,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tavilyEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tavily returned HTTP %d", resp.StatusCode)
	}
	data, err := c.readSearchBounded(resp.Body)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Results []struct {
			Title         string `json:"title"`
			URL           string `json:"url"`
			Content       string `json:"content"`
			PublishedDate string `json:"published_date"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(decoded.Results))
	for _, item := range decoded.Results {
		out = append(out, SearchResult{
			Title:       item.Title,
			URL:         item.URL,
			Snippet:     item.Content,
			PublishedAt: parseDate(item.PublishedDate),
		})
	}
	return out, nil
}

func (c *Client) searchBrave(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	endpoint, err := url.Parse(c.braveEndpoint)
	if err != nil {
		return nil, err
	}
	params := endpoint.Query()
	params.Set("q", query)
	params.Set("count", strconv.Itoa(maxResults))
	endpoint.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Subscription-Token", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("brave returned HTTP %d", resp.StatusCode)
	}
	data, err := c.readSearchBounded(resp.Body)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
				PageAge     string `json:"page_age"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(decoded.Web.Results))
	for _, item := range decoded.Web.Results {
		out = append(out, SearchResult{
			Title:       item.Title,
			URL:         item.URL,
			Snippet:     item.Description,
			PublishedAt: parseDate(item.PageAge),
		})
	}
	return out, nil
}

func (c *Client) searchDuckDuckGo(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	results, err := c.queryDuckDuckGoPage(ctx, c.ddgHTMLEndpoint, query, maxResults, false)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return c.queryDuckDuckGoPage(ctx, c.ddgLiteEndpoint, query, maxResults, true)
}

func (c *Client) queryDuckDuckGoPage(ctx context.Context, endpoint, query string, maxResults int, lite bool) ([]SearchResult, error) {
	form := url.Values{}
	form.Set("q", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; yia-link/1.0)")
	resp, err := c.searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("duckduckgo returned HTTP %d", resp.StatusCode)
	}
	data, err := c.readSearchBounded(resp.Body)
	if err != nil {
		return nil, err
	}
	if lite {
		return parseDuckDuckGoLite(string(data), maxResults), nil
	}
	return parseDuckDuckGoHTML(string(data), maxResults), nil
}

func parseDuckDuckGoHTML(doc string, maxResults int) []SearchResult {
	anchors := reDDGHTMLAnchor.FindAllStringSubmatchIndex(doc, -1)
	if len(anchors) == 0 {
		return nil
	}
	out := make([]SearchResult, 0, min(len(anchors), maxResults))
	for i, loc := range anchors {
		if len(out) >= maxResults {
			break
		}
		rawHref := html.UnescapeString(doc[loc[2]:loc[3]])
		link := unwrapDuckDuckGoURL(rawHref)
		title := stripHTMLInline(doc[loc[4]:loc[5]])
		if link == "" {
			continue
		}
		segEnd := len(doc)
		if i+1 < len(anchors) {
			segEnd = anchors[i+1][0]
		}
		snippet := ""
		if m := reDDGHTMLSnippet.FindStringSubmatch(doc[loc[1]:segEnd]); len(m) > 1 {
			snippet = stripHTMLInline(m[1])
		}
		if title == "" && snippet == "" {
			continue
		}
		out = append(out, SearchResult{Title: title, URL: link, Snippet: snippet})
	}
	return out
}

func parseDuckDuckGoLite(doc string, maxResults int) []SearchResult {
	anchors := reDDGLiteAnchor.FindAllStringSubmatchIndex(doc, -1)
	if len(anchors) == 0 {
		return nil
	}
	out := make([]SearchResult, 0, min(len(anchors), maxResults))
	for i, loc := range anchors {
		if len(out) >= maxResults {
			break
		}
		var rawHref, rawTitle string
		if loc[2] >= 0 && loc[3] >= 0 {
			rawHref = html.UnescapeString(doc[loc[2]:loc[3]])
			rawTitle = doc[loc[4]:loc[5]]
		} else if loc[6] >= 0 && loc[7] >= 0 {
			rawHref = html.UnescapeString(doc[loc[6]:loc[7]])
			rawTitle = doc[loc[8]:loc[9]]
		}
		link := unwrapDuckDuckGoURL(rawHref)
		title := stripHTMLInline(rawTitle)
		if link == "" || title == "" {
			continue
		}
		segEnd := len(doc)
		if i+1 < len(anchors) {
			segEnd = anchors[i+1][0]
		}
		snippet := ""
		if m := reDDGLiteSnippet.FindStringSubmatch(doc[loc[1]:segEnd]); len(m) > 1 {
			snippet = stripHTMLInline(m[1])
		}
		out = append(out, SearchResult{Title: title, URL: link, Snippet: snippet})
	}
	return out
}

func unwrapDuckDuckGoURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if parsed.Path == "/l/" || strings.HasSuffix(parsed.Path, "/l/") {
		if target := strings.TrimSpace(parsed.Query().Get("uddg")); target != "" {
			return target
		}
	}
	if parsed.Scheme == "https" || parsed.Scheme == "http" {
		return raw
	}
	return ""
}

func normalizeResults(items []SearchResult, maxResults int, allowPrivate bool) []SearchResult {
	seen := make(map[string]bool, len(items))
	out := make([]SearchResult, 0, min(len(items), maxResults))
	for _, item := range items {
		if len(out) >= maxResults {
			break
		}
		parsed, err := validatePublicURL(item.URL, allowPrivate)
		if err != nil {
			continue
		}
		parsed.Fragment = ""
		cleanURL := parsed.String()
		if len(cleanURL) > 512 || seen[cleanURL] {
			continue
		}
		title := compactText(item.Title, 160)
		snippet := compactText(item.Snippet, 600)
		if title == "" && snippet == "" {
			continue
		}
		seen[cleanURL] = true
		out = append(out, SearchResult{
			Title:       title,
			URL:         cleanURL,
			Snippet:     snippet,
			PublishedAt: item.PublishedAt,
		})
	}
	return out
}

func validatePublicURL(raw string, allowPrivate bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("url is empty")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, fmt.Errorf("unsupported url scheme %q", parsed.Scheme)
	}
	if parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("invalid url host or credentials not allowed")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return nil, errors.New("empty url hostname")
	}
	if !allowPrivate {
		if host == "localhost" || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return nil, fmt.Errorf("blocked non-public host %q", host)
		}
		if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
			return nil, fmt.Errorf("blocked non-public ip %q", host)
		}
	}
	return parsed, nil
}

func dialPublicOnly(ctx context.Context, dialer *net.Dialer, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPublicIP(ip) {
			return nil, fmt.Errorf("blocked non-public target IP %s", ip.String())
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("resolve host %q failed: %w", host, err)
	}
	var allowed []net.IP
	for _, entry := range ips {
		if !isPublicIP(entry.IP) {
			return nil, fmt.Errorf("host %q resolved to non-public IP %s", host, entry.IP.String())
		}
		allowed = append(allowed, entry.IP)
	}
	var lastErr error
	for _, ip := range allowed {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		// 拒绝 CGNAT (100.64.0.0/10)、0.0.0.0/8、基准测试段 (198.18.0.0/15) 与保留段 (240.0.0.0/4)。
		if v4[0] == 0 || (v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) || (v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) || v4[0] >= 240 {
			return false
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

func isAllowedContentType(ct string) bool {
	if ct == "" {
		return true
	}
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	switch {
	case strings.HasPrefix(ct, "text/"),
		ct == "application/json",
		ct == "application/xhtml+xml",
		ct == "application/xml",
		strings.HasSuffix(ct, "+json"),
		strings.HasSuffix(ct, "+xml"):
		return true
	default:
		return false
	}
}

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
