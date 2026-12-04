package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var _ domainrepo.QuoteProvider = (*QuoteHTTPRepo)(nil)

var errQuoteProvider = errors.New("quote provider unavailable")

// quoteProviderError 仅保留受控失败分类，不透传可能含内部令牌、上游地址或响应正文的底层错误。
type quoteProviderError struct{ reason string }

func (e quoteProviderError) Error() string { return errQuoteProvider.Error() + ": " + e.reason }
func (e quoteProviderError) Unwrap() error { return errQuoteProvider }

func rejectQuoteRedirect(*http.Request, []*http.Request) error {
	return quoteProviderError{reason: "redirect"}
}

func quoteTransportFailure(err error) error {
	var failure quoteProviderError
	if errors.As(err, &failure) {
		return failure
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return quoteProviderError{reason: "timeout"}
	}
	if errors.Is(err, context.Canceled) {
		return quoteProviderError{reason: "canceled"}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return quoteProviderError{reason: "timeout"}
	}
	return quoteProviderError{reason: "network"}
}

// QuoteHTTPRepo 通过受控 HTTP 客户端调用上游名言服务，禁止重定向并限制响应体积。
type QuoteHTTPRepo struct {
	baseURL       string
	internalToken string
	client        *http.Client
}

// NewQuoteHTTPRepo 创建带超时与连接上限的名言 HTTP 仓储；timeout<=0 时使用默认超时。
func NewQuoteHTTPRepo(baseURL, internalToken string, timeout time.Duration) *QuoteHTTPRepo {
	if timeout <= 0 {
		timeout = consts.QuoteHTTPTimeout
	}
	var transport http.RoundTripper
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := base.Clone()
		cloned.MaxConnsPerHost = consts.QuoteMaxFlights
		cloned.ResponseHeaderTimeout = timeout
		transport = cloned
	}
	client := &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: rejectQuoteRedirect,
	}
	return NewQuoteHTTPRepoWithClient(baseURL, internalToken, client)
}

// NewQuoteHTTPRepoWithClient 使用调用方提供的 http.Client 创建名言仓储，并在副本上强制禁止重定向。
func NewQuoteHTTPRepoWithClient(baseURL, internalToken string, client *http.Client) *QuoteHTTPRepo {
	if client == nil {
		return NewQuoteHTTPRepo(baseURL, internalToken, consts.QuoteHTTPTimeout)
	}
	cloned := *client
	cloned.CheckRedirect = rejectQuoteRedirect
	return &QuoteHTTPRepo{
		baseURL:       strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		internalToken: strings.TrimSpace(internalToken),
		client:        &cloned,
	}
}

type quoteAPIResponse struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Author    string `json:"author"`
	Source    string `json:"source"`
	SourceURL string `json:"source_url"`
	Category  string `json:"category"`
	Lang      string `json:"lang"`
	FetchedAt string `json:"fetched_at"`
}

func (r *QuoteHTTPRepo) FetchDaily(ctx context.Context, date string) (*do.QuoteDO, error) {
	if r.baseURL == "" {
		return nil, quoteProviderError{reason: "invalid_base_url"}
	}
	endpoint := r.baseURL + "/api/v1/quotes/daily"
	if date != "" {
		query := url.Values{"date": {date}}
		endpoint += "?" + query.Encode()
	}
	return r.fetchQuote(ctx, endpoint)
}

func (r *QuoteHTTPRepo) FetchRandom(ctx context.Context, exclude string) (*do.QuoteDO, error) {
	if r.baseURL == "" {
		return nil, quoteProviderError{reason: "invalid_base_url"}
	}
	endpoint := r.baseURL + "/api/v1/quotes/random"
	if exclude != "" {
		query := url.Values{"exclude": {exclude}}
		endpoint += "?" + query.Encode()
	}
	return r.fetchQuote(ctx, endpoint)
}

func (r *QuoteHTTPRepo) fetchQuote(ctx context.Context, endpoint string) (*do.QuoteDO, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, quoteProviderError{reason: "network"}
	}
	req.Header.Set("Accept", "application/json")
	if r.internalToken != "" {
		req.Header.Set(consts.QuoteHeaderInternalToken, r.internalToken)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, quoteTransportFailure(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		reason := "http_status"
		if resp.StatusCode == http.StatusTooManyRequests {
			reason = "http_429"
		} else if resp.StatusCode >= 500 && resp.StatusCode < 600 {
			reason = "http_5xx"
		}
		return nil, quoteProviderError{reason: reason}
	}

	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, quoteProviderError{reason: "content_type"}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, consts.QuoteMaxResponseBytes+1))
	if err != nil {
		return nil, quoteTransportFailure(err)
	}
	if len(body) > consts.QuoteMaxResponseBytes {
		return nil, quoteProviderError{reason: "body"}
	}

	var payload quoteAPIResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, quoteProviderError{reason: "json"}
	}

	var fetchedAt time.Time
	if rawTime := strings.TrimSpace(payload.FetchedAt); rawTime != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, rawTime); parseErr == nil {
			fetchedAt = parsed
		}
	}

	return &do.QuoteDO{
		ID:        payload.ID,
		Text:      payload.Text,
		Author:    payload.Author,
		Source:    payload.Source,
		SourceURL: payload.SourceURL,
		Category:  payload.Category,
		Lang:      payload.Lang,
		FetchedAt: fetchedAt,
	}, nil
}
