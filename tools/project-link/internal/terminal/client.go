package terminal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Client 连接本机运行中的 yia-link daemon 共享终端总线（仅 127.0.0.1 loopback）。
type Client struct {
	desc       Descriptor
	httpClient *http.Client
	sseClient  *http.Client
}

// NewClient 根据已校验的本机 Descriptor 构造终端客户端。
func NewClient(desc Descriptor) (*Client, error) {
	if !isLoopbackAddress(desc.Address) || strings.TrimSpace(desc.Secret) == "" {
		return nil, errors.New("invalid loopback terminal descriptor")
	}
	transport := &http.Transport{Proxy: nil}
	return &Client{
		desc: desc,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
		},
		sseClient: &http.Client{
			Transport: transport,
		},
	}, nil
}

func (c *Client) baseURL() string {
	return "http://" + c.desc.Address
}

// Status 查询共享后台当前状态与最近轮次快照。
func (c *Client) Status(ctx context.Context) (*StatusSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+pathStatus, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerSecret, c.desc.Secret)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var snap StatusSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// Send 提交一条终端输入到与手机共享的统一串行队列。
func (c *Client) Send(ctx context.Context, content string) (*SendResponse, error) {
	body, err := json.Marshal(SendRequest{Content: content})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+pathSend, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(headerSecret, c.desc.Secret)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out SendResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Subscribe 订阅共享后台的本机 SSE 实时事件流，直到 ctx 取消或后台关闭。
func (c *Client) Subscribe(ctx context.Context, onEvent func(Event)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+pathEvents, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set(headerSecret, c.desc.Secret)
	resp, err := c.sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return decodeAPIError(resp)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	var dataLines []string
	flush := func() {
		if len(dataLines) == 0 {
			return
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		var ev Event
		if err := json.Unmarshal([]byte(payload), &ev); err == nil && onEvent != nil {
			onEvent(ev)
		}
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	flush()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.EOF
}

// RunInteractive 启动交互式终端附着模式（VS Code / PowerShell / Git Bash / Windows Terminal）。
// 仅断开窗口时退出，绝不停止后台 daemon 或常驻引擎。
func (c *Client) RunInteractive(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var outMu sync.Mutex
	var streamingReqID string
	var wasUncertainBlocked bool
	color := ShouldUseColor(stdout)
	cleanStyle := DefaultCleanStyle()
	style := StyleHelper{Color: color, Clean: cleanStyle}
	var renderer *StreamMarkdownRenderer

	printEvent := func(ev Event) {
		outMu.Lock()
		defer outMu.Unlock()
		switch ev.Type {
		case EventSnapshot:
			if ev.Snapshot == nil {
				return
			}
			s := ev.Snapshot
			wasUncertainBlocked = s.UncertainBlocked
			_, _ = fmt.Fprintln(stdout)
			_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n",
				style.wrap(ansiMuted, "※ "+s.WorkspaceLabel),
				style.EngineTag(s.Engine),
				style.wrap(ansiMuted, fmt.Sprintf("· %s · 共享互通在线 · /style 切配色 · /exit 仅断开窗口", s.WriterState)))
			if s.UncertainBlocked {
				_, _ = fmt.Fprintln(stdout, style.wrap(ansiWarn, ":: 当前存在待核对（uncertain）结果，已暂停派发；请先在网页端核对后再继续。"))
			}
			if len(s.RecentTurns) > 0 {
				for _, t := range s.RecentTurns {
					_, _ = fmt.Fprintf(stdout, "\n%s\n\n", style.UserTurnLine(t.Source, t.Sequence, t.Content))
					if t.Answer != "" {
						RenderMarkdownBlockWithStyle(stdout, color, s.Engine, cleanStyle, t.Answer)
					} else if t.Message != "" {
						_, _ = fmt.Fprintln(stdout, style.StatusNote(t.Status, t.Message))
					}
				}
			}
			if s.ActiveTurn != nil {
				streamingReqID = s.ActiveTurn.RequestID
				renderer = NewStreamMarkdownRendererWithStyle(stdout, color, s.Engine, cleanStyle)
				_, _ = fmt.Fprintf(stdout, "\n%s\n\n", style.UserTurnLine(s.ActiveTurn.Source, s.ActiveTurn.Sequence, s.ActiveTurn.Content))
				if s.ActiveTurn.LiveAnswer != "" {
					renderer.WriteDelta(s.ActiveTurn.LiveAnswer)
				}
			}
			_, _ = fmt.Fprintf(stdout, "\n%s\n%s", style.Rule(), style.Prompt())

		case EventInputQueued:
			if ev.QueueDepth <= 0 {
				_, _ = fmt.Fprintf(stdout, "\n%s\n", style.wrap(ansiMuted, fmt.Sprintf("└ %s 已入队", sourceLabel(ev.Source))))
				break
			}
			_, _ = fmt.Fprintf(stdout, "\n%s\n",
				style.wrap(ansiMuted, fmt.Sprintf("└ %s 已入队（排队 %d）", sourceLabel(ev.Source), ev.QueueDepth)))

		case EventTurnStarted:
			streamingReqID = ev.RequestID
			renderer = NewStreamMarkdownRendererWithStyle(stdout, color, c.desc.Engine, cleanStyle)
			_, _ = fmt.Fprintf(stdout, "\n\n%s\n\n", style.UserTurnLine(ev.Source, ev.Sequence, ev.Content))

		case EventStreamDelta:
			if ev.RequestID == streamingReqID && renderer != nil {
				renderer.WriteDelta(ev.Delta)
			}

		case EventToolEvent:
			if renderer != nil {
				renderer.Flush()
			}
			_, _ = fmt.Fprintln(stdout, style.ToolLine(ev.ToolName, ev.ToolSummary))

		case EventTurnFinished:
			wrote := false
			if renderer != nil {
				renderer.Flush()
				wrote = renderer.WroteAny()
			}
			if !wrote && ev.Answer != "" {
				RenderMarkdownBlockWithStyle(stdout, color, c.desc.Engine, cleanStyle, ev.Answer)
			}
			if ev.Status != "completed" {
				_, _ = fmt.Fprintln(stdout, style.StatusNote(ev.Status, ev.Message))
			}
			streamingReqID = ""
			renderer = nil
			_, _ = fmt.Fprintf(stdout, "\n%s\n%s", style.Rule(), style.Prompt())

		case EventStatusChanged:
			if ev.Engine != "" {
				c.desc.Engine = ev.Engine
			}
			if ev.UncertainBlocked && !wasUncertainBlocked {
				wasUncertainBlocked = true
				_, _ = fmt.Fprintf(stdout, "\n%s\n%s\n%s",
					style.wrap(ansiWarn, ":: 检测到未知执行结果（uncertain），已暂停派发；请核对后继续。"),
					style.Rule(), style.Prompt())
			} else if !ev.UncertainBlocked && wasUncertainBlocked {
				wasUncertainBlocked = false
				_, _ = fmt.Fprintf(stdout, "\n%s%s\n%s\n%s",
					style.wrap(ansiSage, "● "),
					style.wrap(ansiBold+ansiSage, "待核对状态已解除，可继续发送。"),
					style.Rule(), style.Prompt())
			}
		}
	}

	subErrCh := make(chan error, 1)
	go func() {
		subErrCh <- c.Subscribe(runCtx, printEvent)
	}()

	inputDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdin)
		scanner.Buffer(make([]byte, 32<<10), 256<<10)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				outMu.Lock()
				_, _ = fmt.Fprint(stdout, style.Prompt())
				outMu.Unlock()
				continue
			}
			fields := strings.Fields(strings.ToLower(line))
			if len(fields) > 0 && fields[0] == "/style" {
				outMu.Lock()
				nextClean, changed, usage := parseStyleCommand(fields, cleanStyle)
				if changed {
					cleanStyle = nextClean
					style.Clean = cleanStyle
					renderer.SetCleanStyle(cleanStyle)
					label := "冰青模式（vivid）"
					if cleanStyle {
						label = "素雅模式（clean）"
					}
					_, _ = fmt.Fprintf(stdout, "%s\n%s", style.wrap(ansiMuted, "  ⎿ 已切换为 "+label), style.Prompt())
				} else {
					_, _ = fmt.Fprintf(stdout, "%s\n%s", style.wrap(ansiMuted, "  ⎿ "+usage), style.Prompt())
				}
				outMu.Unlock()
				continue
			}
			switch strings.ToLower(line) {
			case "/exit", "/quit":
				inputDone <- nil
				return
			case "/status":
				s, err := c.Status(runCtx)
				outMu.Lock()
				if err != nil {
					_, _ = fmt.Fprintf(stderr, "查询状态失败: %v\n", err)
				} else {
					_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n%s",
						style.wrap(ansiMuted, "※ "+s.WorkspaceLabel),
						style.EngineTag(s.Engine),
						style.wrap(ansiMuted, fmt.Sprintf("epoch=%d  writer=%s  uncertain=%v  queued=%d", s.SwitchEpoch, s.WriterState, s.UncertainBlocked, s.QueueDepth)),
						style.Prompt())
				}
				outMu.Unlock()
				continue
			}
			resp, err := c.Send(runCtx, line)
			if err != nil {
				outMu.Lock()
				_, _ = fmt.Fprintf(stderr, "%s\n%s", style.wrap(ansiErr, "  ⎿ 发送被拒绝: "+err.Error()), style.Prompt())
				outMu.Unlock()
				continue
			}
			outMu.Lock()
			if resp.QueueDepth > 1 {
				_, _ = fmt.Fprintf(stdout, "%s\n", style.wrap(ansiMuted, fmt.Sprintf("  ⎿ 已入队 %s（排队 %d）", resp.RequestID, resp.QueueDepth)))
			}
			outMu.Unlock()
		}
		inputDone <- scanner.Err()
	}()

	select {
	case <-runCtx.Done():
		return nil
	case err := <-inputDone:
		cancel()
		return err
	case err := <-subErrCh:
		cancel()
		if err == nil || errors.Is(err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("shared daemon stream disconnected: %w", err)
	}
}

// SendAndWait 向共享后台发送单条终端消息并实时打印直至该轮次结束（适用于脚本与验收）。
func (c *Client) SendAndWait(ctx context.Context, content string, stdout, stderr io.Writer) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu          sync.Mutex
		targetReqID string
		streamed    bool
		buffered    []Event
	)
	readyCh := make(chan struct{}, 1)
	doneCh := make(chan error, 1)

	handleEvent := func(ev Event) {
		switch ev.Type {
		case EventSnapshot:
			select {
			case readyCh <- struct{}{}:
			default:
			}
		case EventStreamDelta:
			if ev.RequestID == targetReqID {
				streamed = true
				_, _ = fmt.Fprint(stdout, ev.Delta)
			}
		case EventToolEvent:
			if ev.RequestID == targetReqID {
				_, _ = fmt.Fprintf(stderr, "[tool] %s: %s\n", ev.ToolName, ev.ToolSummary)
			}
		case EventTurnFinished:
			if ev.RequestID == targetReqID {
				if streamed {
					_, _ = fmt.Fprintln(stdout)
				} else if ev.Answer != "" {
					_, _ = fmt.Fprintln(stdout, ev.Answer)
				}
				if ev.Status != "completed" {
					doneCh <- fmt.Errorf("turn finished with status=%s: %s", ev.Status, ev.Message)
				} else {
					doneCh <- nil
				}
			}
		}
	}

	subErrCh := make(chan error, 1)
	go func() {
		subErrCh <- c.Subscribe(runCtx, func(ev Event) {
			mu.Lock()
			defer mu.Unlock()
			if targetReqID == "" && ev.Type != EventSnapshot {
				buffered = append(buffered, ev)
				return
			}
			handleEvent(ev)
		})
	}()

	select {
	case <-readyCh:
	case err := <-subErrCh:
		return err
	case <-runCtx.Done():
		return runCtx.Err()
	}

	resp, err := c.Send(runCtx, content)
	if err != nil {
		cancel()
		return err
	}
	mu.Lock()
	targetReqID = resp.RequestID
	for _, ev := range buffered {
		handleEvent(ev)
	}
	buffered = nil
	mu.Unlock()

	select {
	case err := <-doneCh:
		cancel()
		return err
	case err := <-subErrCh:
		cancel()
		if err == nil {
			return io.EOF
		}
		return err
	case <-runCtx.Done():
		return runCtx.Err()
	}
}

func parseStyleCommand(fields []string, currentClean bool) (nextClean bool, changed bool, usage string) {
	if len(fields) == 1 {
		return !currentClean, true, ""
	}
	if len(fields) == 2 {
		switch fields[1] {
		case "clean":
			return true, true, ""
		case "vivid":
			return false, true, ""
		}
	}
	return currentClean, false, "用法：/style [vivid|clean]（不带参数直接切换）"
}

func sourceLabel(source string) string {
	if source == "mobile" {
		return "手机"
	}
	return "电脑终端"
}

func decodeAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil && strings.TrimSpace(body.Error) != "" {
		return fmt.Errorf("http %d: %s", resp.StatusCode, body.Error)
	}
	return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
}
