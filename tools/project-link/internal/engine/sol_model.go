package engine

import (
	"context"
	"encoding/json"
	"strings"
)

// configuredModelParams 只覆盖明确的模型配置，不变更原生threadId或引擎身份。
func (a *SolAdapter) configuredModelParams(method string, params any) any {
	model := strings.TrimSpace(a.cfg.Model)
	if model == "" || (method != "thread/start" && method != "thread/resume" && method != "turn/start") {
		return params
	}
	original, ok := params.(map[string]any)
	if !ok {
		return params
	}
	configured := make(map[string]any, len(original)+1)
	for key, value := range original {
		configured[key] = value
	}
	configured["model"] = model
	return configured
}

func (a *SolAdapter) sendRPCRequest(ctx context.Context, tr solTransport, id int64, method string, params any) error {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  a.configuredModelParams(method, params),
	})
	if err != nil {
		return err
	}
	return tr.writeMessage(ctx, raw)
}
