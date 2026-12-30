package engine

import (
	"context"
	"encoding/json"
	"fmt"
)

type jsonRPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcCallError struct {
	code    int
	message string
}

func (e *rpcCallError) Error() string {
	return fmt.Sprintf("json-rpc error (%d): %s", e.code, e.message)
}

func (a *SolAdapter) sendRPCNotification(ctx context.Context, tr solTransport, method string, params any) error {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	return tr.writeMessage(ctx, raw)
}

func (a *SolAdapter) awaitRPCResponse(ctx context.Context, tr solTransport, expectedID int64) (json.RawMessage, error) {
	for {
		raw, err := tr.readMessage(ctx)
		if err != nil {
			return nil, err
		}
		var msg jsonRPCMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if len(msg.ID) == 0 || !rpcIDMatches(msg.ID, expectedID) {
			continue
		}
		if msg.Error != nil {
			return nil, &rpcCallError{code: msg.Error.Code, message: msg.Error.Message}
		}
		return msg.Result, nil
	}
}

func rpcIDMatches(raw json.RawMessage, expected int64) bool {
	var num int64
	if err := json.Unmarshal(raw, &num); err == nil {
		return num == expected
	}
	return false
}
