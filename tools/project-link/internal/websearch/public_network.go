package websearch

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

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
