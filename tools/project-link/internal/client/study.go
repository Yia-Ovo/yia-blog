package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"yia-link/internal/protocol"
)

const studyBasePath = "/api/blog/v1/device/ai/study"

func (c *HTTPClient) Study(ctx context.Context, linkID, studyID string) (*protocol.StudySnapshot, error) {
	query := url.Values{"origin_link_id": {linkID}, "study_id": {studyID}}
	var result protocol.StudySnapshot
	err := c.studyRequest(ctx, http.MethodGet, "?"+query.Encode(), nil, &result)
	return &result, err
}

func (c *HTTPClient) SaveStudy(ctx context.Context, req protocol.SaveStudyReq) (*protocol.StudySnapshot, error) {
	var result protocol.StudySnapshot
	err := c.studyRequest(ctx, http.MethodPost, "/save", req, &result)
	return &result, err
}

func (c *HTTPClient) SaveStudyTurn(ctx context.Context, req protocol.SaveStudyTurnReq) (*protocol.StudySnapshot, error) {
	var result protocol.StudySnapshot
	err := c.studyRequest(ctx, http.MethodPost, "/turn", req, &result)
	return &result, err
}

func (c *HTTPClient) studyRequest(ctx context.Context, method, suffix string, value, out any) error {
	var body io.Reader
	if value != nil {
		raw, err := json.Marshal(value)
		if err != nil { return fmt.Errorf("encode study request: %w", err) }
		body = bytes.NewReader(raw)
	}
	endpoint := studyBasePath + suffix
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, body)
	if err != nil { return c.sanitizeErr(err) }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" { req.Header.Set("Authorization", "Bearer "+c.token) }
	resp, err := c.httpClient.Do(req)
	if err != nil { return c.sanitizeErr(fmt.Errorf("study request failed: %w", err)) }
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil { return c.sanitizeErr(err) }
	if len(raw) > maxResponseBytes { return &APIError{Endpoint: studyBasePath, HTTPStatus: resp.StatusCode, Msg: "study response exceeds limit"} }
	var env protocol.Envelope[json.RawMessage]
	if json.Unmarshal(raw, &env) != nil { return &APIError{Endpoint: studyBasePath, HTTPStatus: resp.StatusCode, Msg: "invalid study response"} }
	if resp.StatusCode != http.StatusOK || env.Code != protocol.CodeOK {
		message := strings.TrimSpace(env.Msg)
		if message == "" { message = "study request not accepted" }
		return &APIError{Endpoint: studyBasePath, HTTPStatus: resp.StatusCode, Code: env.Code, Msg: c.sanitizeText(message)}
	}
	if len(env.Data) == 0 || string(env.Data) == "null" { return &APIError{Endpoint: studyBasePath, HTTPStatus: resp.StatusCode, Msg: "missing study snapshot"} }
	if json.Unmarshal(env.Data, out) != nil { return &APIError{Endpoint: studyBasePath, HTTPStatus: resp.StatusCode, Msg: "invalid study snapshot"} }
	return nil
}
