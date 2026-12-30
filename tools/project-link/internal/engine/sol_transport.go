package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/worker"
)

type solTransport interface {
	writeMessage(ctx context.Context, payload []byte) error
	readMessage(ctx context.Context) ([]byte, error)
	close(grace time.Duration) error
	stderrSummary() string
}

type solStdioTransport struct {
	proc *ndjsonProcess
}

func (t *solStdioTransport) writeMessage(_ context.Context, payload []byte) error {
	return t.proc.writeLine(payload)
}

func (t *solStdioTransport) readMessage(ctx context.Context) ([]byte, error) {
	return t.proc.readLine(ctx)
}

func (t *solStdioTransport) close(grace time.Duration) error {
	return t.proc.stop(grace)
}

func (t *solStdioTransport) stderrSummary() string {
	return t.proc.stderr.String()
}

type solWSTransport struct {
	conn *realtime.Conn
}

func (t *solWSTransport) writeMessage(ctx context.Context, payload []byte) error {
	to := 8 * time.Second
	if d, ok := ctx.Deadline(); ok {
		if rem := time.Until(d); rem > 0 && rem < to {
			to = rem
		}
	}
	return t.conn.WriteText(payload, to)
}

func (t *solWSTransport) readMessage(ctx context.Context) ([]byte, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		to := 30 * time.Second
		if d, ok := ctx.Deadline(); ok {
			if rem := time.Until(d); rem > 0 && rem < to {
				to = rem
			}
		}
		op, payload, err := t.conn.ReadFrame(to)
		if err != nil {
			return nil, err
		}
		switch op {
		case realtime.OpcodePing:
			_ = t.conn.WritePong(payload, 5*time.Second)
		case realtime.OpcodePong:
		case realtime.OpcodeClose:
			_ = t.conn.WriteFrame(realtime.OpcodeClose, payload, 5*time.Second)
			return nil, realtime.ErrCloseReceived
		case realtime.OpcodeText:
			return payload, nil
		}
	}
}

func (t *solWSTransport) close(_ time.Duration) error {
	_ = t.conn.WriteClose(1000, "shutdown", time.Second)
	return t.conn.Close()
}

func (t *solWSTransport) stderrSummary() string {
	return ""
}

func (a *SolAdapter) startStdioProcess() (solTransport, *worker.ExecResult, error) {
	cmdName := strings.TrimSpace(a.cfg.Command)
	if cmdName == "" {
		cmdName = "codex"
	}
	resolved, err := ResolveExecutable(cmdName, a.cfg.ResolveOpts)
	if err != nil {
		res := worker.ExecResult{
			Status:  protocol.InputFailed,
			Message: fmt.Sprintf("resolve codex executable failed: %v", err),
		}
		return nil, &res, nil
	}

	args := make([]string, 0, len(a.cfg.PreArgs)+3)
	args = append(args, a.cfg.PreArgs...)
	args = append(args, "app-server", "--listen", "stdio://")

	procCtx, cancelProc := context.WithCancel(context.Background())
	cmd := buildCommand(procCtx, resolved, args, a.cfg.WorkDir, a.cfg.Env)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		cancelProc()
		return nil, nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		cancelProc()
		return nil, nil, err
	}
	stderrBuf := &boundedBuffer{limit: maxCapturedStderrBytes}
	cmd.Stderr = stderrBuf
	tree, err := startManagedProcess(cmd, cancelProc)
	if err != nil {
		return nil, nil, err
	}

	proc := &ndjsonProcess{
		cmd:        cmd,
		stdin:      stdinPipe,
		lines:      make(chan readLineResult, 64),
		waitDone:   make(chan error, 1),
		stderr:     stderrBuf,
		cancelProc: cancelProc,
		tree:       tree,
	}

	go func() {
		defer close(proc.lines)
		reader := bufio.NewReaderSize(stdoutPipe, 64<<10)
		for {
			line, err := readNDJSONLine(reader, maxNDJSONLineBytes)
			if len(line) > 0 {
				proc.lines <- readLineResult{line: line}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					proc.lines <- readLineResult{err: err}
				}
				return
			}
		}
	}()
	go func() {
		proc.waitDone <- cmd.Wait()
		close(proc.waitDone)
	}()

	return &solStdioTransport{proc: proc}, nil, nil
}

func (a *SolAdapter) dialWS(ctx context.Context, endpoint string) (solTransport, error) {
	headers := make(http.Header)
	if tok := strings.TrimSpace(a.cfg.BearerToken); tok != "" {
		headers.Set("Authorization", "Bearer "+tok)
	}
	dialCtx, cancel := context.WithTimeout(ctx, a.cfg.StartupTimeout)
	defer cancel()
	conn, err := realtime.Dial(dialCtx, endpoint, headers)
	if err != nil {
		return nil, err
	}
	return &solWSTransport{conn: conn}, nil
}
