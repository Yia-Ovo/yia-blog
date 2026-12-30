package engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

type readLineResult struct {
	line []byte
	err  error
}

type boundedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	orig := len(p)
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		return orig, nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	_, _ = b.buf.Write(p)
	return orig, nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

type ndjsonProcess struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	lines      chan readLineResult
	waitDone   chan error
	stderr     *boundedBuffer
	fatal      chan error
	sessionID  string
	cancelProc context.CancelFunc
	writeMu    sync.Mutex
	closeOnce  sync.Once
	tree       processTree
	stopErr    error
}

func (p *ndjsonProcess) writeLine(payload []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	line := make([]byte, len(payload)+1)
	copy(line, payload)
	line[len(payload)] = '\n'
	_, err := p.stdin.Write(line)
	return err
}

func (p *ndjsonProcess) readLine(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-p.fatal:
		return nil, err
	case res, ok := <-p.lines:
		if !ok {
			return nil, io.EOF
		}
		return res.line, res.err
	}
}

func readNDJSONLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := r.ReadLine()
		if len(chunk) > 0 {
			if buf.Len()+len(chunk) > maxBytes {
				return nil, fmt.Errorf("ndjson line exceeds %d bytes", maxBytes)
			}
			buf.Write(chunk)
		}
		if err != nil {
			if buf.Len() > 0 && errors.Is(err, io.EOF) {
				return bytes.TrimSpace(buf.Bytes()), nil
			}
			return nil, err
		}
		if !isPrefix {
			trimmed := bytes.TrimSpace(buf.Bytes())
			if len(trimmed) == 0 {
				buf.Reset()
				continue
			}
			return trimmed, nil
		}
	}
}
