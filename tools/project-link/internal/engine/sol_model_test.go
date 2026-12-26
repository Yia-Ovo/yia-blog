package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/worker"
)

type modelRPCRequest struct {
	Method string
	Params map[string]any
}
type modelRPCTransport struct {
	requests  []modelRPCRequest
	responses [][]byte
}

func (tr *modelRPCTransport) writeMessage(_ context.Context, raw []byte) error {
	var message jsonRPCMessage
	if err := json.Unmarshal(raw, &message); err != nil {
		return err
	}
	var params map[string]any
	if err := json.Unmarshal(message.Params, &params); err != nil {
		return err
	}
	tr.requests = append(tr.requests, modelRPCRequest{Method: message.Method, Params: params})
	appendResponse := func(value any) { data, _ := json.Marshal(value); tr.responses = append(tr.responses, data) }
	switch message.Method {
	case "thread/start":
		appendResponse(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": map[string]any{"thread": map[string]string{"id": "sol-thread-started"}}})
	case "thread/resume":
		appendResponse(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": map[string]any{"threadId": params["threadId"]}})
	case "turn/start":
		appendResponse(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": map[string]any{"threadId": params["threadId"], "turn": map[string]string{"id": "fake-turn"}}})
		appendResponse(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": params["threadId"], "turn": map[string]string{"id": "fake-turn", "status": "completed", "answer": "sol-model-contract"}}})
	default:
		return errors.New("unexpected fake RPC method: " + message.Method)
	}
	return nil
}
func (tr *modelRPCTransport) readMessage(context.Context) ([]byte, error) {
	if len(tr.responses) == 0 {
		return nil, io.EOF
	}
	next := tr.responses[0]
	tr.responses = tr.responses[1:]
	return next, nil
}
func (*modelRPCTransport) close(time.Duration) error { return nil }
func (*modelRPCTransport) stderrSummary() string     { return "" }

func TestSolModelRPCContractStartResumeAndTurn(t *testing.T) {
	for _, model := range []string{"gpt-6.1-sol", "gpt-custom-explicit", ""} {
		t.Run("model="+model, func(t *testing.T) {
			transport := &modelRPCTransport{}
			adapter := NewSolAdapter(SolAdapterConfig{Model: model})
			thread, fastFail, err := adapter.bindThread(context.Background(), transport, "")
			if err != nil || fastFail != nil || thread != "sol-thread-started" {
				t.Fatalf("start: %s %+v %v", thread, fastFail, err)
			}
			adapter.transport, adapter.activeThreadID = transport, thread
			result, err := adapter.Execute(context.Background(), worker.ExecRequest{Engine: protocol.EngineSol, NativeSessionID: "sol-thread-resumed", Content: "继续公考第165题"})
			if err != nil || result.Status != protocol.InputCompleted {
				t.Fatalf("execute: %+v %v", result, err)
			}
			if len(transport.requests) != 3 {
				t.Fatalf("unexpected replay/request count: %+v", transport.requests)
			}
			for i, method := range []string{"thread/start", "thread/resume", "turn/start"} {
				request := transport.requests[i]
				if request.Method != method {
					t.Fatalf("method %d: %s", i, request.Method)
				}
				value, present := request.Params["model"]
				if model == "" && present {
					t.Fatalf("empty config overwrote native default: %+v", request)
				}
				if model != "" && (!present || value != model) {
					t.Fatalf("explicit model missing: %+v", request)
				}
			}
			if transport.requests[1].Params["threadId"] != "sol-thread-resumed" || transport.requests[2].Params["threadId"] != "sol-thread-resumed" {
				t.Fatal("native thread identity changed")
			}
			input := transport.requests[2].Params["input"].([]any)
			if input[0].(map[string]any)["text"] != "继续公考第165题" {
				t.Fatal("user input changed")
			}
		})
	}
}

func TestSolModelFactoryAndProvisionerPreserveConfiguration(t *testing.T) {
	executor, err := NewExecutor(FactoryOptions{Engine: protocol.EngineSol, SolModel: " gpt-6.1-sol "})
	if err != nil {
		t.Fatal(err)
	}
	adapter, ok := executor.(*SolAdapter)
	if !ok || adapter.cfg.Model != "gpt-6.1-sol" {
		t.Fatalf("factory model not passed: %#v", executor)
	}
	// 测试替身是当前Go测试程序，绝不启动codex或调用模型。
	provisioner := NewSolProvisioner(FactoryOptions{SolCommand: os.Args[0], SolPreArgs: []string{"-test.run=TestEngineHelperProcess", "--", "sol"}, SolEnv: []string{"GO_WANT_ENGINE_HELPER=1"}, SolModel: "gpt-6.1-sol"})
	prepared, thread, err := provisioner(context.Background(), state.Binding{}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Stop(context.Background())
	preparedAdapter, ok := prepared.(*SolAdapter)
	if !ok || preparedAdapter.cfg.Model != "gpt-6.1-sol" || thread != "codex_thread_new_001" {
		t.Fatalf("provisioner model/thread not passed: %#v %s", prepared, thread)
	}
}

func TestSolConfiguredModelDoesNotMutateCallerOrInitialization(t *testing.T) {
	adapter := NewSolAdapter(SolAdapterConfig{Model: "gpt-6.1-sol"})
	original := map[string]any{"threadId": "sol-native-id"}
	configured := adapter.configuredModelParams("thread/resume", original).(map[string]any)
	if _, ok := original["model"]; ok {
		t.Fatal("original RPC parameters changed")
	}
	if configured["model"] != "gpt-6.1-sol" || configured["threadId"] != "sol-native-id" {
		t.Fatal("model or identity changed")
	}
	initialized := adapter.configuredModelParams("initialize", original).(map[string]any)
	if _, ok := initialized["model"]; ok {
		t.Fatal("initialize unexpectedly received model")
	}
}
