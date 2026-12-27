package engine

import (
	"bufio"
	"context"
	"errors"
	"io"
)

// readNDJSONOutput 独立读取有界大行，进程取消后释放等待中的发送，避免提前终止留下读协程。
func readNDJSONOutput(ctx context.Context, proc *ndjsonProcess, output io.Reader) {
	defer close(proc.lines)
	reader := bufio.NewReaderSize(output, 64<<10)
	for {
		line, err := readNDJSONLine(reader, maxNDJSONLineBytes)
		if len(line) > 0 {
			select {
			case proc.lines <- readLineResult{line: line}:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				select {
				case proc.lines <- readLineResult{err: err}:
				case <-ctx.Done():
					return
				}
			}
			return
		}
	}
}
