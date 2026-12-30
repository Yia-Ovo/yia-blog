package engine

import (
	"context"
	"time"
)

// StreamEventKind 归一化 agy / claude stream-json 单行输出事件类型。
type StreamEventKind string

const (
	StreamEventIgnore    StreamEventKind = "ignore"
	StreamEventInit      StreamEventKind = "init"
	StreamEventDelta     StreamEventKind = "delta"
	StreamEventToolEvent StreamEventKind = "tool_event"
	StreamEventResult    StreamEventKind = "result"
	StreamEventControl   StreamEventKind = "control"
	StreamEventFatal     StreamEventKind = "fatal" // 明确错误诊断，无 result 结帧证明。
)

// StreamEvent 是薄 StreamCodec 解码后的统一内部流事件。
type StreamEvent struct {
	Kind                 StreamEventKind
	SessionID            string
	TurnID               string
	Delta                string
	ToolName             string
	ToolSummary          string
	ResultStatus         string // protocol.InputCompleted | protocol.InputFailed | protocol.InputUncertain
	Answer               string
	ErrorMessage         string
	StartupFailureReason string
	ControlRequestID     string
	ControlOK            bool
}

// StreamCodec 将 agy / claude 的 CLI 参数、握手探活与 NDJSON 编解码差异收敛为薄接口。
type StreamCodec interface {
	Engine() string
	DefaultCommand() string
	BuildArgs(sessionID string) []string
	Handshake(ctx context.Context, proc *ndjsonProcess, targetSessionID string) (string, error)
	EncodeUserMessage(content string) ([]byte, error)
	DecodeLine(line []byte) (StreamEvent, error)
}

// NDJSONRunnerConfig 配置共享 NDJSON 子进程持续流执行器。
type NDJSONRunnerConfig struct {
	Codec           StreamCodec
	Command         string
	PreArgs         []string
	Env             []string
	WorkDir         string
	StartupTimeout  time.Duration
	ShutdownTimeout time.Duration
	ResolveOpts     ResolveOptions
}
