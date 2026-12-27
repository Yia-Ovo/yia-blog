package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"yia-link/internal/protocol"
)

const cloudChatBasePath = "/api/blog/v1/device/ai/chat"

func (c *HTTPClient) OpenCloudChat(ctx context.Context, req protocol.CloudChatOpenReq) (*protocol.CloudChatView, error) {
	var result protocol.CloudChatView
	err := c.cloudChatRequest(ctx, http.MethodPost, "/open", req, &result)
	return &result, err
}

func (c *HTTPClient) CloudConversation(ctx context.Context, linkID, conversationID string) (*protocol.CloudConversation, error) {
	query := url.Values{"origin_link_id": {linkID}, "id": {conversationID}}
	var result protocol.CloudConversation
	err := c.cloudChatRequest(ctx, http.MethodGet, "/conversation?"+query.Encode(), nil, &result)
	return &result, err
}

func (c *HTTPClient) SelectCloudModel(ctx context.Context, req protocol.CloudChatModelReq) (*protocol.CloudConversation, error) {
	var result protocol.CloudConversation
	err := c.cloudChatRequest(ctx, http.MethodPost, "/model", req, &result)
	return &result, err
}

func (c *HTTPClient) SendCloudMessage(ctx context.Context, req protocol.CloudChatSendReq) (*protocol.CloudConversation, error) {
	var result protocol.CloudConversation
	err := c.cloudChatRequest(ctx, http.MethodPost, "/send", req, &result)
	return &result, err
}

// SubscribeCloudChat 订阅同一云端聊天的实时正文；取消后释放连接，不触发消息重发。
func (c *HTTPClient) SubscribeCloudChat(ctx context.Context, linkID, conversationID string, receive func(protocol.CloudStreamUpdate)) error {
	query := url.Values{"origin_link_id": {linkID}, "id": {conversationID}}
	endpoint := cloudChatBasePath + "/events?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+endpoint, nil)
	if err != nil {
		return c.sanitizeErr(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	// 独立流式客户端共享既有 Transport，但不沿用短请求的总超时。
	streamHTTP := &http.Client{Transport: c.httpClient.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := streamHTTP.Do(req)
	if err != nil {
		return c.sanitizeErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var env protocol.Envelope[json.RawMessage]
		_ = json.Unmarshal(raw, &env)
		message := strings.TrimSpace(env.Msg)
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return &APIError{Endpoint: cloudChatBasePath + "/events", HTTPStatus: resp.StatusCode, Code: env.Code, Msg: c.sanitizeText(message)}
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return errors.New("cloud stream is not available")
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 16<<10), 256<<10)
	var kind string
	var data strings.Builder
	flush := func() error {
		if data.Len() == 0 {
			kind = ""
			return nil
		}
		raw := strings.TrimSuffix(data.String(), "\n")
		data.Reset()
		var update protocol.CloudStreamUpdate
		if kind == "snapshot" {
			var value protocol.CloudStreamSnapshot
			if json.Unmarshal([]byte(raw), &value) != nil || value.ConversationID != conversationID {
				return errors.New("invalid cloud stream snapshot")
			}
			update.Snapshot = &value
		} else {
			var value protocol.CloudStreamEvent
			if json.Unmarshal([]byte(raw), &value) != nil || value.ConversationID != conversationID {
				return errors.New("invalid cloud stream event")
			}
			if value.Type == "" {
				value.Type = kind
			}
			switch value.Type {
			case "delta", "status", "done", "error":
				update.Event = &value
			default:
				kind = ""
				return nil
			}
		}
		kind = ""
		if receive != nil {
			receive(update)
		}
		return nil
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			kind = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			if data.Len()+len(line) > 256<<10 {
				return errors.New("cloud stream event exceeds limit")
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			data.WriteByte('\n')
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := scanner.Err(); err != nil {
		return c.sanitizeErr(err)
	}
	if err := flush(); err != nil {
		return err
	}
	return io.EOF
}

func (c *HTTPClient) cloudChatRequest(ctx context.Context, method, suffix string, value, out any) error {
	var body io.Reader
	if value != nil {
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encode cloud chat request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	endpoint := cloudChatBasePath + suffix
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, body)
	if err != nil {
		return c.sanitizeErr(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	requestHTTP := *c.httpClient
	requestHTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := requestHTTP.Do(req)
	if err != nil {
		return c.sanitizeErr(fmt.Errorf("cloud chat request failed: %w", err))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return c.sanitizeErr(err)
	}
	if len(raw) > maxResponseBytes {
		return &APIError{Endpoint: cloudChatBasePath, HTTPStatus: resp.StatusCode, Msg: "cloud chat response exceeds limit"}
	}
	var env protocol.Envelope[json.RawMessage]
	if json.Unmarshal(raw, &env) != nil {
		return &APIError{Endpoint: cloudChatBasePath, HTTPStatus: resp.StatusCode, Msg: "invalid cloud chat response"}
	}
	if resp.StatusCode != http.StatusOK || env.Code != protocol.CodeOK {
		message := strings.TrimSpace(env.Msg)
		if message == "" {
			message = "cloud chat request not accepted"
		}
		return &APIError{Endpoint: cloudChatBasePath, HTTPStatus: resp.StatusCode, Code: env.Code, Msg: c.sanitizeText(message)}
	}
	if len(env.Data) == 0 || string(bytes.TrimSpace(env.Data)) == "null" {
		return &APIError{Endpoint: cloudChatBasePath, HTTPStatus: resp.StatusCode, Msg: "missing cloud chat data"}
	}
	if json.Unmarshal(env.Data, out) != nil {
		return &APIError{Endpoint: cloudChatBasePath, HTTPStatus: resp.StatusCode, Msg: "invalid cloud chat data"}
	}
	return nil
}
