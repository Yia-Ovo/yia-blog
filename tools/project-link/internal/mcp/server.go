package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"yia-link/internal/websearch"
	"yia-link/internal/worker"
)

const (
	JSONRPCVersion     = "2.0"
	MCPProtocolVersion = "2024-11-05"
	ServerName         = "yia-link"
	ServerVersion      = "0.1.0"
	maxLineBytes       = 4 << 20
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []contentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

// Server 实现基于 stdio NDJSON 的 JSON-RPC 2.0 MCP Server。
// 严格规则：stdout 只能输出协议帧，一切日志必须写往 stderr（LogWriter）。
type Server struct {
	ctrl   worker.ControlAPI
	web    websearch.Service
	in     io.Reader
	out    io.Writer
	logOut io.Writer
	outMu  sync.Mutex
}

// NewServer 创建 MCP Server；logOut 应指向 os.Stderr 或测试缓冲，绝不可指向 stdout。
func NewServer(ctrl worker.ControlAPI, in io.Reader, out io.Writer, logOut io.Writer) (*Server, error) {
	if ctrl == nil {
		return nil, errors.New("mcp server requires control service")
	}
	if in == nil || out == nil {
		return nil, errors.New("mcp server requires stdin and stdout")
	}
	if logOut == nil {
		logOut = io.Discard
	}
	return &Server{
		ctrl:   ctrl,
		web:    websearch.NewClient(),
		in:     in,
		out:    out,
		logOut: logOut,
	}, nil
}

// SetWebService 允许测试注入受控联网搜索/抓取实现，默认使用 websearch.NewClient()。
func (s *Server) SetWebService(web websearch.Service) {
	if s != nil && web != nil {
		s.web = web
	}
}

// Serve 阻塞读取 stdin JSON-RPC 2.0 帧并响应，直到 EOF 或 ctx 取消。
func (s *Server) Serve(ctx context.Context) error {
	reader := bufio.NewReaderSize(s.in, 64<<10)
	for {
		if ctx.Err() != nil {
			return nil
		}
		line, err := readLineLimited(reader, maxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(bytes.TrimSpace(line)) > 0 {
					s.handleRawFrame(ctx, line)
				}
				return nil
			}
			s.logf("stdin read error: %v", err)
			return err
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		s.handleRawFrame(ctx, line)
	}
}

func readLineLimited(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if len(buf)+len(part) > limit {
			return nil, fmt.Errorf("mcp frame exceeds %d bytes", limit)
		}
		buf = append(buf, part...)
		if err != nil {
			return buf, err
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

func (s *Server) handleRawFrame(ctx context.Context, raw []byte) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		})
		return
	}
	if req.JSONRPC != "" && req.JSONRPC != JSONRPCVersion {
		if len(req.ID) > 0 {
			s.writeResponse(rpcResponse{
				JSONRPC: JSONRPCVersion,
				ID:      req.ID,
				Error:   &rpcError{Code: -32600, Message: "invalid jsonrpc version"},
			})
		}
		return
	}

	// JSON-RPC 通知（无 id）不输出任何响应帧。
	isNotification := len(bytes.TrimSpace(req.ID)) == 0

	switch req.Method {
	case "initialize":
		if isNotification {
			return
		}
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": MCPProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    ServerName,
					"version": ServerVersion,
				},
			},
		})
	case "notifications/initialized":
		// 严格作为通知消费，不向 stdout 写回任何内容。
		s.logf("mcp client initialized")
	case "ping":
		if isNotification {
			return
		}
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Result:  map[string]any{},
		})
	case "tools/list":
		if isNotification {
			return
		}
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Result: map[string]any{
				"tools": toolCatalog(),
			},
		})
	case "tools/call":
		if isNotification {
			return
		}
		s.handleToolsCall(ctx, req)
	default:
		if isNotification {
			return
		}
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		})
	}
}

func (s *Server) handleToolsCall(ctx context.Context, req rpcRequest) {
	var params callToolParams
	if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Error:   &rpcError{Code: -32602, Message: "invalid tools/call params"},
		})
		return
	}

	args := params.Arguments
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte("{}")
	}

	var (
		payload any
		callErr error
	)
	switch params.Name {
	case "link_enable":
		var in worker.EnableInput
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		payload, callErr = s.ctrl.Enable(ctx, in)
	case "link_disable":
		var in worker.DisableInput
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		payload, callErr = s.ctrl.Disable(ctx, in)
	case "link_status":
		var in worker.StatusInput
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		payload, callErr = s.ctrl.Status(ctx, in)
	case "link_handoff_sol":
		var in worker.HandoffSolInput
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		payload, callErr = s.ctrl.HandoffSol(ctx, in)
	case "web_search":
		var in struct {
			Query      string `json:"query"`
			MaxResults int    `json:"max_results"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		if s.web == nil {
			callErr = errors.New("web search service is not configured")
		} else {
			payload, callErr = s.web.Search(ctx, in.Query, in.MaxResults)
		}
	case "web_fetch":
		var in struct {
			URL      string `json:"url"`
			MaxChars int    `json:"max_chars"`
			Offset   int    `json:"offset"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			s.writeInvalidParams(req.ID, err)
			return
		}
		if s.web == nil {
			callErr = errors.New("web fetch service is not configured")
		} else {
			payload, callErr = s.web.Fetch(ctx, in.URL, in.MaxChars, in.Offset)
		}
	default:
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)},
		})
		return
	}

	if callErr != nil {
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Result: callToolResult{
				IsError: true,
				Content: []contentBlock{{Type: "text", Text: callErr.Error()}},
			},
		})
		return
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		s.writeResponse(rpcResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Result: callToolResult{
				IsError: true,
				Content: []contentBlock{{Type: "text", Text: fmt.Sprintf("encode tool result: %v", err)}},
			},
		})
		return
	}
	s.writeResponse(rpcResponse{
		JSONRPC: JSONRPCVersion,
		ID:      req.ID,
		Result: callToolResult{
			Content: []contentBlock{{Type: "text", Text: string(encoded)}},
		},
	})
}

func (s *Server) writeInvalidParams(id json.RawMessage, err error) {
	s.writeResponse(rpcResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("invalid tool arguments: %v", err)},
	})
}

func (s *Server) writeResponse(resp rpcResponse) {
	raw, err := json.Marshal(resp)
	if err != nil {
		s.logf("marshal rpc response failed: %v", err)
		return
	}
	raw = append(raw, '\n')
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if _, err := s.out.Write(raw); err != nil {
		s.logf("write rpc response failed: %v", err)
	}
}

func (s *Server) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(s.logOut, "[yia-link/mcp] "+format+"\n", args...)
}

func toolCatalog() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "link_enable",
			Description: "Explicitly enable dual-end project link for a verified trusted workspace and native agent session.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project_id", "workspace_path", "engine", "native_session_id"},
				"properties": map[string]any{
					"link_id":            map[string]any{"type": "string"},
					"project_id":         map[string]any{"type": "string"},
					"workspace_path":     map[string]any{"type": "string"},
					"workspace_label":    map[string]any{"type": "string"},
					"engine":             map[string]any{"type": "string", "enum": []string{"sol", "cc", "neon", "codex", "claude", "agy"}},
					"native_session_id":  map[string]any{"type": "string"},
					"allow_sol_fallback": map[string]any{"type": "boolean"},
					"history_anchor":     map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "link_disable",
			Description: "Explicitly disable dual-end project link while preserving history and releasing the single-writer lock.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"link_id":        map[string]any{"type": "string"},
					"workspace_path": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "link_status",
			Description: "Inspect local project link bindings, writer state, switch_epoch, and SessionLedger status (path-free view).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"link_id":        map[string]any{"type": "string"},
					"workspace_path": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "link_handoff_sol",
			Description: "Confirm original engine stop, freeze SessionLedger, and acknowledge handoff to Sol (supports waiting_sol and activated).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"handoff_id"},
				"properties": map[string]any{
					"link_id":        map[string]any{"type": "string"},
					"workspace_path": map[string]any{"type": "string"},
					"handoff_id":     map[string]any{"type": "string"},
					"ledger_id":      map[string]any{"type": "string"},
					"sol_ready":      map[string]any{"type": "boolean"},
					"to_session_id":  map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "web_search",
			Description: "Search public web pages using a sanitized query (read-only; works without Anthropic native web_search gateway support).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": map[string]any{
					"query":       map[string]any{"type": "string", "description": "Search keywords (public topics only, never secrets)."},
					"max_results": map[string]any{"type": "integer", "minimum": 1, "maximum": 8},
				},
			},
		},
		{
			Name:        "web_fetch",
			Description: "Fetch and extract readable text from a public HTTP/HTTPS web page or JSON/text resource (read-only, SSRF-protected, supports pagination via offset).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"url"},
				"properties": map[string]any{
					"url":       map[string]any{"type": "string", "description": "Public http:// or https:// URL to fetch."},
					"max_chars": map[string]any{"type": "integer", "minimum": 200, "maximum": 30000},
					"offset":    map[string]any{"type": "integer", "minimum": 0},
				},
			},
		},
	}
}
