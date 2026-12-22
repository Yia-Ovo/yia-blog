package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	duckDuckGoHTMLEndpoint = "https://html.duckduckgo.com/html/"
	duckDuckGoLiteEndpoint = "https://lite.duckduckgo.com/lite/"
	tavilySearchEndpoint   = "https://api.tavily.com/search"
	braveSearchEndpoint    = "https://api.search.brave.com/res/v1/web/search"
)

var errWebSearchUnavailable = errors.New("web search unavailable")

// AIWebSearchHTTPRepo 仅访问服务端固定白名单搜索端点；拒绝重定向与超大响应，避免任意 URL 代理。
type AIWebSearchHTTPRepo struct {
	provider        string
	apiKey          string
	client          *http.Client
	ddgHTMLEndpoint string
	ddgLiteEndpoint string
	tavilyEndpoint  string
	braveEndpoint   string
}

func NewAIWebSearchHTTPRepo(provider, apiKey string) *AIWebSearchHTTPRepo {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxConnsPerHost = 4
	transport.ResponseHeaderTimeout = consts.AIWebSearchTimeout
	return &AIWebSearchHTTPRepo{
		provider: strings.ToLower(strings.TrimSpace(provider)),
		apiKey:   strings.TrimSpace(apiKey),
		client: &http.Client{
			Timeout:   consts.AIWebSearchTimeout,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		ddgHTMLEndpoint: duckDuckGoHTMLEndpoint,
		ddgLiteEndpoint: duckDuckGoLiteEndpoint,
		tavilyEndpoint:  tavilySearchEndpoint,
		braveEndpoint:   braveSearchEndpoint,
	}
}

func (r *AIWebSearchHTTPRepo) Search(ctx context.Context, query string, maxResults int) ([]do.AIWebSearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errWebSearchUnavailable
	}
	if maxResults <= 0 || maxResults > 8 {
		maxResults = consts.AIWebSearchMaxResults
	}
	switch r.provider {
	case consts.AIWebSearchProviderTavily:
		if r.apiKey == "" {
			return nil, errWebSearchUnavailable
		}
		return r.searchTavily(ctx, query, maxResults)
	case consts.AIWebSearchProviderBrave:
		if r.apiKey == "" {
			return nil, errWebSearchUnavailable
		}
		return r.searchBrave(ctx, query, maxResults)
	default:
		return r.searchDuckDuckGo(ctx, query, maxResults)
	}
}

func (r *AIWebSearchHTTPRepo) readBounded(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, consts.AIWebSearchMaxBodyBytes+1))
	if err != nil || len(data) > consts.AIWebSearchMaxBodyBytes {
		return nil, errWebSearchUnavailable
	}
	return data, nil
}

func (r *AIWebSearchHTTPRepo) searchTavily(ctx context.Context, query string, maxResults int) ([]do.AIWebSearchResult, error) {
	payload, err := json.Marshal(map[string]any{
		"query":        query,
		"search_depth": "basic",
		"max_results":  maxResults,
	})
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.tavilyEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errWebSearchUnavailable
	}
	data, err := r.readBounded(resp.Body)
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
	if json.Unmarshal(data, &decoded) != nil {
		return nil, errWebSearchUnavailable
	}
	now := time.Now()
	out := make([]do.AIWebSearchResult, 0, min(len(decoded.Results), maxResults))
	for _, item := range decoded.Results {
		if len(out) >= maxResults {
			break
		}
		out = append(out, do.AIWebSearchResult{
			Title:       item.Title,
			URL:         item.URL,
			Snippet:     item.Content,
			PublishedAt: parseWebSearchDate(item.PublishedDate, now),
		})
	}
	return out, nil
}

func (r *AIWebSearchHTTPRepo) searchBrave(ctx context.Context, query string, maxResults int) ([]do.AIWebSearchResult, error) {
	endpoint, err := url.Parse(r.braveEndpoint)
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	params := endpoint.Query()
	params.Set("q", query)
	params.Set("count", strconv.Itoa(maxResults))
	endpoint.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	req.Header.Set("X-Subscription-Token", r.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errWebSearchUnavailable
	}
	data, err := r.readBounded(resp.Body)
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
	if json.Unmarshal(data, &decoded) != nil {
		return nil, errWebSearchUnavailable
	}
	now := time.Now()
	out := make([]do.AIWebSearchResult, 0, min(len(decoded.Web.Results), maxResults))
	for _, item := range decoded.Web.Results {
		if len(out) >= maxResults {
			break
		}
		out = append(out, do.AIWebSearchResult{
			Title:       item.Title,
			URL:         item.URL,
			Snippet:     item.Description,
			PublishedAt: parseWebSearchDate(item.PageAge, now),
		})
	}
	return out, nil
}

func (r *AIWebSearchHTTPRepo) searchDuckDuckGo(ctx context.Context, query string, maxResults int) ([]do.AIWebSearchResult, error) {
	results, err := r.queryDuckDuckGoPage(ctx, r.ddgHTMLEndpoint, query, maxResults, false)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	if ctx.Err() != nil {
		return nil, errWebSearchUnavailable
	}
	return r.queryDuckDuckGoPage(ctx, r.ddgLiteEndpoint, query, maxResults, true)
}

func (r *AIWebSearchHTTPRepo) queryDuckDuckGoPage(ctx context.Context, endpoint, query string, maxResults int, lite bool) ([]do.AIWebSearchResult, error) {
	form := url.Values{}
	form.Set("q", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; yia-blog/1.0)")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, errWebSearchUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errWebSearchUnavailable
	}
	data, err := r.readBounded(resp.Body)
	if err != nil {
		return nil, err
	}
	if lite {
		return parseDuckDuckGoLite(data, maxResults), nil
	}
	return parseDuckDuckGoHTML(data, maxResults), nil
}

func parseDuckDuckGoHTML(body []byte, maxResults int) []do.AIWebSearchResult {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	now := time.Now()
	var results []do.AIWebSearchResult
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if len(results) >= maxResults {
			return
		}
		if node.Type == html.ElementNode && node.Data == "div" && hasHTMLClass(node, "result") && !hasHTMLClass(node, "result--ad") {
			title, link, snippet := extractDDGHTMLBlock(node)
			if link != "" && (title != "" || snippet != "") {
				results = append(results, do.AIWebSearchResult{
					Title:       title,
					URL:         link,
					Snippet:     snippet,
					PublishedAt: now,
				})
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return results
}

func extractDDGHTMLBlock(block *html.Node) (title, link, snippet string) {
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			if node.Data == "a" && hasHTMLClass(node, "result__a") && link == "" {
				link = unwrapDuckDuckGoURL(htmlAttr(node, "href"))
				title = extractNodeText(node)
				return
			}
			if hasHTMLClass(node, "result__snippet") && snippet == "" {
				snippet = extractNodeText(node)
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(block)
	return title, link, snippet
}

func parseDuckDuckGoLite(body []byte, maxResults int) []do.AIWebSearchResult {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	now := time.Now()
	var results []do.AIWebSearchResult
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if len(results) >= maxResults {
			return
		}
		if node.Type == html.ElementNode {
			if node.Data == "a" && hasHTMLClass(node, "result-link") {
				link := unwrapDuckDuckGoURL(htmlAttr(node, "href"))
				title := extractNodeText(node)
				if link != "" && title != "" {
					results = append(results, do.AIWebSearchResult{
						Title:       title,
						URL:         link,
						PublishedAt: now,
					})
				}
				return
			}
			if node.Data == "td" && hasHTMLClass(node, "result-snippet") && len(results) > 0 && results[len(results)-1].Snippet == "" {
				results[len(results)-1].Snippet = extractNodeText(node)
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return results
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
		target := strings.TrimSpace(parsed.Query().Get("uddg"))
		if target != "" {
			return target
		}
	}
	if parsed.Scheme == "https" || parsed.Scheme == "http" {
		return raw
	}
	return ""
}

func hasHTMLClass(node *html.Node, target string) bool {
	for _, attr := range node.Attr {
		if attr.Key != "class" {
			continue
		}
		for _, field := range strings.Fields(attr.Val) {
			if field == target {
				return true
			}
		}
	}
	return false
}

func htmlAttr(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func extractNodeText(node *html.Node) string {
	var builder strings.Builder
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.ElementNode && (current.Data == "script" || current.Data == "style") {
			return
		}
		if current.Type == html.TextNode {
			builder.WriteString(current.Data)
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return strings.Join(strings.Fields(builder.String()), " ")
}

func parseWebSearchDate(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return fallback
}
