package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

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
