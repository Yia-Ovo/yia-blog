package cloudchat

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/terminal"
)

// SendAndWait 只发送一次，后续仅只读轮询；关闭窗口不取消服务器上的回答。
func (s *Session) SendAndWait(ctx context.Context, content string, stdout, stderr io.Writer) error {
	requestID, err := s.Send(ctx, content)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "请求 %s 已发送到共享云端聊天。\n", requestID)
	waitCtx, cancel := context.WithTimeout(ctx, s.opts.WaitTimeout)
	defer cancel()
	ticker := time.NewTicker(s.opts.PollInterval)
	defer ticker.Stop()
	for {
		if result, found := resultFor(s.view.Conversation, requestID); found && (result.Status == "completed" || result.Status == "failed") {
			_, _ = fmt.Fprintf(stdout, "● %s\n", s.modelLabel(result.ModelKey))
			terminal.RenderMarkdownBlockWithStyle(stdout, terminal.ShouldUseColor(stdout), rendererEngine(result.ModelKey), terminal.DefaultCleanStyle(), result.Content)
			if result.Status == "failed" {
				return errors.New("本轮回答失败，原提问和结果已保留在共享聊天。")
			}
			return nil
		}
		select {
		case <-waitCtx.Done():
			return &PendingError{RequestID: requestID, Cause: waitCtx.Err()}
		case <-ticker.C:
			if _, err := s.Refresh(waitCtx); err != nil {
				return &PendingError{RequestID: requestID, Cause: err}
			}
		}
	}
}

type inputLine struct {
	text string
	err  error
}

// RunInteractive 轮询同一云端聊天，使手机和网页新增消息也显示在当前终端。
func (s *Session) RunInteractive(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if closer, ok := stdin.(io.Closer); ok {
		defer closer.Close()
	}
	lines := make(chan inputLine, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdin)
		scanner.Buffer(make([]byte, 4096), 64<<10)
		for scanner.Scan() {
			select {
			case lines <- inputLine{text: scanner.Text()}:
			case <-runCtx.Done():
				return
			}
		}
		if err := scanner.Err(); err != nil {
			select {
			case lines <- inputLine{err: err}:
			case <-runCtx.Done():
			}
		}
	}()
	color, clean := terminal.ShouldUseColor(stdout), terminal.DefaultCleanStyle()
	style := terminal.StyleHelper{Color: color, Clean: clean}
	streams := &terminalStream{out: stdout, session: s, color: color, clean: clean, turns: map[string]*terminalStreamTurn{}}
	seen := map[string]protocol.CloudMessage{}
	currentModel := s.view.Conversation.ModelKey
	_, _ = fmt.Fprintf(stdout, "\n※ %s · 云端共享聊天 · %s\n/model 选择模型 · /check 核对请求 · /exit 仅退出窗口\n", s.view.Conversation.Title, s.modelLabel(currentModel))
	render := func() {
		visible := make(map[string]struct{}, len(s.view.Conversation.Messages))
		for _, message := range s.view.Conversation.Messages {
			visible[message.ID] = struct{}{}
			old, exists := seen[message.ID]
			if exists && old.Content == message.Content && old.Status == message.Status && old.ModelKey == message.ModelKey {
				continue
			}
			seen[message.ID] = message
			switch message.Role {
			case "user":
				if !exists {
					_, _ = fmt.Fprintf(stdout, "\n> %s\n", message.Content)
				}
			case "assistant":
				if streams.finish(message) {
					if message.Status == "failed" {
						_, _ = fmt.Fprintln(stdout, style.StatusNote("failed", "本轮未完成；原文记录保留。"))
					}
					continue
				}
				if message.Status == "pending" && message.Content == "" {
					_, _ = fmt.Fprintln(stdout, "└ 正在回答…")
					continue
				}
				_, _ = fmt.Fprintf(stdout, "\n● %s\n", s.modelLabel(message.ModelKey))
				terminal.RenderMarkdownBlockWithStyle(stdout, color, rendererEngine(message.ModelKey), clean, message.Content)
				if message.Status == "failed" {
					_, _ = fmt.Fprintln(stdout, style.StatusNote("failed", "本轮未完成；原文记录保留。"))
				}
			}
		}
		for id := range seen {
			if _, found := visible[id]; !found {
				delete(seen, id)
			}
		}
		if next := s.view.Conversation.ModelKey; next != currentModel {
			currentModel = next
			_, _ = fmt.Fprintf(stdout, "\n└ 后续消息使用 %s。\n", s.modelLabel(next))
		}
	}
	render()
	if pending, err := s.Pending(); err != nil {
		return err
	} else if pending != nil {
		_, _ = fmt.Fprintln(stderr, (&PendingError{RequestID: pending.Request.RequestID}).Error())
	}
	_, _ = fmt.Fprint(stdout, style.Prompt())
	ticker := time.NewTicker(s.opts.PollInterval)
	defer ticker.Stop()
	streamUpdates := make(chan protocol.CloudStreamUpdate, 64)
	streamErrors := make(chan error, 1)
	streamClient, supportsStreaming := s.client.(streamingClient)
	streamRunning := false
	var retryStreamAt time.Time
	startStream := func() {
		if !supportsStreaming || streamRunning {
			return
		}
		streamRunning = true
		conversationID := s.view.Conversation.ID
		go func() {
			err := streamClient.SubscribeCloudChat(runCtx, s.opts.LinkID, conversationID, func(update protocol.CloudStreamUpdate) {
				select {
				case streamUpdates <- update:
				case <-runCtx.Done():
				}
			})
			select {
			case streamErrors <- err:
			case <-runCtx.Done():
			}
		}()
	}
	startStream()
	lastError := ""
	for {
		select {
		case <-runCtx.Done():
			return runCtx.Err()
		case update := <-streamUpdates:
			if refresh := streams.receive(update); refresh {
				if _, err := s.Refresh(runCtx); err == nil {
					render()
				}
			}
		case <-streamErrors:
			streamRunning = false
			retryStreamAt = time.Now().Add(5 * time.Second)
			_, _ = fmt.Fprintln(stderr, "实时连接暂时中断，已通过定时查询保持两端同步。")
		case <-ticker.C:
			if !streamRunning && !time.Now().Before(retryStreamAt) {
				startStream()
			}
			if _, err := s.Refresh(runCtx); err != nil {
				if message := err.Error(); message != lastError {
					_, _ = fmt.Fprintln(stderr, message)
					lastError = message
				}
				continue
			}
			lastError = ""
			render()
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			if line.err != nil {
				return line.err
			}
			content := strings.TrimSpace(line.text)
			if content == "" {
				_, _ = fmt.Fprint(stdout, style.Prompt())
				continue
			}
			fields := strings.Fields(content)
			var commandErr error
			switch fields[0] {
			case "/exit", "/quit":
				return nil
			case "/models":
				s.printModels(stdout)
			case "/model":
				if len(fields) == 1 {
					s.printModels(stdout)
					_, _ = fmt.Fprintln(stdout, "输入 /model sol 或 /model 序号选择模型。")
				} else if len(fields) == 2 {
					model := fields[1]
					if index, err := strconv.Atoi(model); err == nil && index >= 1 && index <= len(s.view.Models) {
						model = s.view.Models[index-1].ID
					}
					commandErr = s.SelectModel(runCtx, model)
				} else {
					commandErr = errors.New("用法：/model [模型或序号]")
				}
			case "/check":
				var message string
				message, commandErr = s.Check(runCtx)
				if commandErr == nil {
					_, _ = fmt.Fprintln(stdout, message)
				}
			case "/retry":
				var requestID string
				requestID, commandErr = s.Retry(runCtx)
				if commandErr == nil {
					_, _ = fmt.Fprintf(stdout, "└ 已复查原请求 %s，未创建新提问。\n", requestID)
				}
			case "/style":
				if len(fields) == 1 {
					clean = !clean
				} else if len(fields) == 2 && (fields[1] == "clean" || fields[1] == "vivid") {
					clean = fields[1] == "clean"
				} else {
					commandErr = errors.New("用法：/style [vivid|clean]")
				}
				style.Clean = clean
				streams.clean = clean
				for _, value := range streams.turns {
					if value.renderer != nil {
						value.renderer.SetCleanStyle(clean)
					}
				}
			case "/help":
				_, _ = fmt.Fprintln(stdout, "/model [模型] · /models · /check · /retry（固定原请求） · /style · /exit")
			default:
				if strings.HasPrefix(fields[0], "/") {
					commandErr = errors.New("未知命令；使用 /help 查看。")
				} else {
					_, commandErr = s.Send(runCtx, line.text)
				}
			}
			if commandErr != nil {
				_, _ = fmt.Fprintln(stderr, commandErr)
			}
			render()
			_, _ = fmt.Fprint(stdout, style.Prompt())
		}
	}
}

func (s *Session) printModels(out io.Writer) {
	for index, option := range s.view.Models {
		mark := " "
		if option.ID == s.view.Conversation.ModelKey {
			mark = "✓"
		}
		_, _ = fmt.Fprintf(out, "%s %d. %s · %s (%s)\n", mark, index+1, option.Name, option.Model, option.ID)
	}
}

func (s *Session) modelLabel(key string) string {
	for _, option := range s.view.Models {
		if option.ID == key {
			return option.Name + " · " + option.Model
		}
	}
	if key == "" {
		return "实际模型未标明"
	}
	return key
}

func rendererEngine(key string) string {
	if key == "gemini" {
		return "neon"
	}
	return key
}
