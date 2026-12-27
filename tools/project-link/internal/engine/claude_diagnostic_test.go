package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/worker"
)

func TestClaudeCodecRecognizesTerminalErrorWithoutResult(t *testing.T) {
	for _, line := range []string{
		`{"type":"error","error":{"type":"unrecognized_model","message":"configured model unavailable"}}`,
		`{"type":"error","message":"unrecognized_model: model unavailable"}`,
		`{"type":"system","subtype":"error","error":{"message":"model unavailable"}}`,
		`{"type":"stream_event","event":{"type":"error","error":{"message":"upstream rejected model"}}}`,
	} {
		ev, err := NewClaudeCodec().DecodeLine([]byte(line))
		if err != nil || string(ev.Kind) != "fatal" || ev.ErrorMessage == "" {
			t.Fatalf("terminal error was ignored while waiting for result: event=%+v err=%v", ev, err)
		}
	}
	for _, line := range []string{`{"type":"system","subtype":"status"}`, `{"type":"progress","message":"still running"}`} {
		ev, _ := NewClaudeCodec().DecodeLine([]byte(line))
		if string(ev.Kind) == "fatal" {
			t.Fatal("ordinary progress became terminal failure")
		}
	}
}

func TestClaudeDiagnosticHelper(t *testing.T) {
	if os.Getenv("GO_WANT_CLAUDE_DIAGNOSTIC_HELPER") != "1" {
		return
	}
	mode := os.Getenv("CLAUDE_DIAGNOSTIC_MODE")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var input struct {
			Type      string `json:"type"`
			RequestID string `json:"request_id"`
		}
		if json.Unmarshal(scanner.Bytes(), &input) != nil {
			os.Exit(3)
		}
		if input.Type == "control_request" {
			if mode == "startup" {
				fmt.Fprintln(os.Stderr, "[claude-code:unrecognized_model] {\"model\":\"synthetic-model\"}")
				time.Sleep(5 * time.Second)
				os.Exit(0)
			}
			fmt.Fprintf(os.Stdout, "{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":%q,\"response\":{\"session_id\":\"diagnostic-session01\"}}}\n", input.RequestID)
			continue
		}
		if input.Type != "user" {
			continue
		}
		if path := os.Getenv("CLAUDE_DIAGNOSTIC_INPUTS"); path != "" {
			file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				os.Exit(4)
			}
			fmt.Fprintln(file, "one input")
			file.Close()
		}
		if mode == "benign" {
			fmt.Fprintln(os.Stderr, "ordinary warning: connection was retried")
			fmt.Fprintln(os.Stdout, `{"type":"result","subtype":"success","session_id":"diagnostic-session01","result":"completed normally"}`)
			continue
		}
		fmt.Fprintln(os.Stdout, `{"type":"stream_event","delta":"partial original answer"}`)
		if mode == "stderr" {
			fmt.Fprintln(os.Stderr, strings.Repeat("ordinary startup warning ", 400))
			fmt.Fprint(os.Stderr, "[claude-code:unrec")
			time.Sleep(20 * time.Millisecond)
			fmt.Fprintln(os.Stderr, "ognized_model] {\"model\":\"synthetic-model\",\"api_key\":\"synthetic-private-key\"}")
		} else {
			fmt.Fprintln(os.Stdout, `{"type":"error","error":{"type":"unrecognized_model","message":"configured model unavailable"}}`)
		}
		time.Sleep(5 * time.Second)
		os.Exit(0)
	}
	os.Exit(0)
}

func TestClaudeRunnerStopsTerminalDiagnosticPromptlyAndNeverReplays(t *testing.T) {
	for _, mode := range []string{"stderr", "json", "startup", "benign"} {
		t.Run(mode, func(t *testing.T) {
			inputs := filepath.Join(t.TempDir(), "inputs.txt")
			runner, err := NewNDJSONRunner(NDJSONRunnerConfig{Codec: NewClaudeCodec(), Command: os.Args[0], PreArgs: []string{"-test.run=^TestClaudeDiagnosticHelper$", "--"}, Env: []string{"GO_WANT_CLAUDE_DIAGNOSTIC_HELPER=1", "CLAUDE_DIAGNOSTIC_MODE=" + mode, "CLAUDE_DIAGNOSTIC_INPUTS=" + inputs}, StartupTimeout: 3 * time.Second, ShutdownTimeout: 100 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			defer runner.Stop(context.Background())
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			started := time.Now()
			res, execErr := runner.Execute(ctx, worker.ExecRequest{NativeSessionID: "diagnostic-session01", Content: "connection test"})
			if time.Since(started) > 2*time.Second {
				t.Fatal("terminal diagnostic waited for the execution timeout")
			}
			if mode == "benign" {
				if execErr != nil || res.Status != protocol.InputCompleted {
					t.Fatalf("benign warning terminated successful answer: %+v %v", res, execErr)
				}
				return
			}
			if mode == "startup" {
				if execErr != nil || res.Status != protocol.InputFailed {
					t.Fatalf("pre-input diagnostic became uncertain: %+v %v", res, execErr)
				}
			} else {
				if execErr == nil || res.Status != protocol.InputUncertain || res.Answer != "partial original answer" {
					t.Fatalf("sent input must preserve partial answer and uncertain gate: %+v %v", res, execErr)
				}
			}
			if strings.Contains(res.Message, "synthetic-private-key") {
				t.Fatal("terminal diagnostic leaked a synthetic credential")
			}
			raw, _ := os.ReadFile(inputs)
			expected := 1
			if mode == "startup" {
				expected = 0
			}
			if strings.Count(string(raw), "one input") != expected {
				t.Fatal("engine replayed input or sent before failed startup")
			}
		})
	}
}
