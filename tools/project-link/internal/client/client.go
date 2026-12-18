package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"yia-link/internal/protocol"
)

const (
	deviceLinkBasePath = "/api/blog/v1/device/ai/link"
	maxResponseBytes   = 2 << 20
	defaultHTTPTimeout = 10 * time.Second
)

// DeviceClient 抽象 M1 设备端 8 条 HTTP 路由，便于控制面与 Worker 注入假服务端测试。
type DeviceClient interface {
	Register(ctx context.Context, req protocol.RegisterReq) (*protocol.LinkView, error)
	Disable(ctx context.Context, req protocol.DeviceDisableReq) (*protocol.LinkView, error)
	Heartbeat(ctx context.Context, req protocol.HeartbeatReq) (*protocol.LinkView, error)
	MirrorInput(ctx context.Context, req protocol.MirrorInputReq) (*protocol.InputView, error)
	Claim(ctx context.Context, req protocol.ClaimReq) (*protocol.ClaimResp, error)
	Report(ctx context.Context, req protocol.ReportReq) (*protocol.ReportResp, error)
	UploadLedger(ctx context.Context, req protocol.LedgerReq) (*protocol.SessionLedgerView, error)
	AckStopHandoff(ctx context.Context, req protocol.AckStopReq) (*protocol.AckStopResp, error)
}

// APIError 表示服务端返回非 200 业务码或非 200 HTTP 状态码的结构化错误（不含 Bearer Token）。
type APIError struct {
	HTTPStatus int
	Code       int
	Msg        string
	Endpoint   string
}

func (e *APIError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("yia-link api %s failed (http=%d, code=%d): %s", e.Endpoint, e.HTTPStatus, e.Code, e.Msg)
	}
	return fmt.Sprintf("yia-link api %s failed (http=%d): %s", e.Endpoint, e.HTTPStatus, e.Msg)
}

// HTTPClient 封装 8 条 /api/blog/v1/device/ai/link/* 路由与 Bearer Token 脱敏错误处理。
type HTTPClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewHTTPClient 创建设备端 HTTP 客户端；baseURL 如 http://127.0.0.1:8081。
func NewHTTPClient(baseURL, token string, httpClient *http.Client) (*HTTPClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("server base url is required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &HTTPClient{
		baseURL:    baseURL,
		token:      strings.TrimSpace(token),
		httpClient: httpClient,
	}, nil
}

func (c *HTTPClient) Register(ctx context.Context, req protocol.RegisterReq) (*protocol.LinkView, error) {
	var out protocol.LinkView
	if err := c.postJSON(ctx, "/register", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) Disable(ctx context.Context, req protocol.DeviceDisableReq) (*protocol.LinkView, error) {
	var out protocol.LinkView
	if err := c.postJSON(ctx, "/disable", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) Heartbeat(ctx context.Context, req protocol.HeartbeatReq) (*protocol.LinkView, error) {
	var out protocol.LinkView
	if err := c.postJSON(ctx, "/heartbeat", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) MirrorInput(ctx context.Context, req protocol.MirrorInputReq) (*protocol.InputView, error) {
	var out protocol.InputView
	if err := c.postJSON(ctx, "/input/mirror", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) Claim(ctx context.Context, req protocol.ClaimReq) (*protocol.ClaimResp, error) {
	var out protocol.ClaimResp
	if err := c.postJSON(ctx, "/claim", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) Report(ctx context.Context, req protocol.ReportReq) (*protocol.ReportResp, error) {
	var out protocol.ReportResp
	if err := c.postJSON(ctx, "/report", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) UploadLedger(ctx context.Context, req protocol.LedgerReq) (*protocol.SessionLedgerView, error) {
	var out protocol.SessionLedgerView
	if err := c.postJSON(ctx, "/ledger", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) AckStopHandoff(ctx context.Context, req protocol.AckStopReq) (*protocol.AckStopResp, error) {
	var out protocol.AckStopResp
	if err := c.postJSON(ctx, "/handoff/ack-stop", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) postJSON(ctx context.Context, path string, payload any, out any) error {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s request: %w", path, err)
	}
	endpoint := deviceLinkBasePath + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return c.sanitizeErr(fmt.Errorf("build request %s: %w", endpoint, err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return c.sanitizeErr(fmt.Errorf("request %s failed: %w", endpoint, err))
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return c.sanitizeErr(fmt.Errorf("read %s response: %w", endpoint, err))
	}
	if len(rawResp) > maxResponseBytes {
		return &APIError{
			HTTPStatus: resp.StatusCode,
			Endpoint:   endpoint,
			Msg:        "response body exceeds size limit",
		}
	}

	var env protocol.Envelope[json.RawMessage]
	if err := json.Unmarshal(rawResp, &env); err != nil {
		return &APIError{
			HTTPStatus: resp.StatusCode,
			Endpoint:   endpoint,
			Msg:        c.sanitizeText("invalid JSON response envelope"),
		}
	}

	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &APIError{
			HTTPStatus: resp.StatusCode,
			Code:       env.Code,
			Msg:        c.sanitizeText(msg),
			Endpoint:   endpoint,
		}
	}
	if env.Code != protocol.CodeOK {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = "server returned non-OK code"
		}
		return &APIError{
			HTTPStatus: resp.StatusCode,
			Code:       env.Code,
			Msg:        c.sanitizeText(msg),
			Endpoint:   endpoint,
		}
	}

	if out != nil && len(env.Data) > 0 && string(bytes.TrimSpace(env.Data)) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode %s data payload: %w", endpoint, err)
		}
	}
	return nil
}

func (c *HTTPClient) sanitizeText(text string) string {
	if c.token != "" {
		text = strings.ReplaceAll(text, c.token, "[REDACTED]")
	}
	return text
}

func (c *HTTPClient) sanitizeErr(err error) error {
	if err == nil || c.token == "" {
		return err
	}
	raw := err.Error()
	if !strings.Contains(raw, c.token) {
		return err
	}
	return errors.New(strings.ReplaceAll(raw, c.token, "[REDACTED]"))
}
