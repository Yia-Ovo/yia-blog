// Package cloudchat 把终端接入网页与手机共用的云端原文聊天，不运行本机工具。
package cloudchat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"yia-link/internal/lock"
	"yia-link/internal/protocol"
)

// Client 只暴露云端聊天接口，无法派发本机 CLI 或工具任务。
type Client interface {
	OpenCloudChat(context.Context, protocol.CloudChatOpenReq) (*protocol.CloudChatView, error)
	CloudConversation(context.Context, string, string) (*protocol.CloudConversation, error)
	SelectCloudModel(context.Context, protocol.CloudChatModelReq) (*protocol.CloudConversation, error)
	SendCloudMessage(context.Context, protocol.CloudChatSendReq) (*protocol.CloudConversation, error)
}

type Options struct {
	StateDir       string
	LinkID         string
	StudyID        string
	ConversationID string
	ContextMode    string
	ModelKey       string
	PollInterval   time.Duration
	WaitTimeout    time.Duration
}

// Session 是一个终端窗口；模型选择和聊天内容的真实来源始终是服务器。
type Session struct {
	client       Client
	opts         Options
	view         protocol.CloudChatView
	pendingStore pendingStore
}

// PendingError 表示本机仍保存待核对请求，错误只公开标识，不回显原文或凭据。
type PendingError struct {
	RequestID string
	Cause     error
}

func (e *PendingError) Error() string {
	message := fmt.Sprintf("请求 %s 尚未确认完成；原提问已保留。使用 /check 核对，当前没有重新发送。", e.RequestID)
	if e.Cause != nil {
		message += " " + e.Cause.Error()
	}
	return message
}

func (e *PendingError) Unwrap() error { return e.Cause }

func New(client Client, opts Options) (*Session, error) {
	if client == nil || !protocol.IsValidProjectLinkID(opts.LinkID) || strings.TrimSpace(opts.StateDir) == "" {
		return nil, errors.New("cloud chat requires a client, trusted source link and private state directory")
	}
	if opts.ContextMode == "" {
		opts.ContextMode = "project"
	}
	if opts.ContextMode != "project" {
		return nil, errors.New("云端项目入口当前只支持 project；通用网页聊天继续使用原网页入口。")
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.WaitTimeout <= 0 {
		opts.WaitTimeout = 5 * time.Minute
	}
	opts.ModelKey = NormalizeModel(opts.ModelKey)
	root, err := filepath.Abs(opts.StateDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "cloud-chat"), 0o700); err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(opts.LinkID + "\x00" + opts.StudyID + "\x00" + opts.ContextMode + "\x00" + opts.ConversationID))
	locks, err := lock.NewManager(root)
	if err != nil {
		return nil, err
	}
	return &Session{client: client, opts: opts, pendingStore: pendingStore{directory: filepath.Join(root, "cloud-chat", hex.EncodeToString(key[:])+".pending"), locks: locks, lockKey: "ws_" + hex.EncodeToString(key[:24])}}, nil
}

// NormalizeModel 只处理用户友好别名，未知注册 ID 保持原值交由服务器验证。
func NormalizeModel(raw string) string {
	value := strings.TrimSpace(raw)
	switch strings.ToLower(value) {
	case "neon":
		return "gemini"
	case "sol", "cc", "default", "gemini":
		return strings.ToLower(value)
	default:
		return value
	}
}

// Open 恢复同一聊天；有待核对请求时不附带模型变更。
func (s *Session) Open(ctx context.Context) (*protocol.CloudChatView, error) {
	pending, err := s.pendingStore.load()
	if err != nil {
		return nil, err
	}
	request := protocol.CloudChatOpenReq{OriginLinkID: s.opts.LinkID, StudyID: s.opts.StudyID, ConversationID: s.opts.ConversationID, ContextMode: s.opts.ContextMode, ModelKey: s.opts.ModelKey}
	if pending != nil {
		request.ConversationID, request.ModelKey = pending.Request.ConversationID, ""
	}
	view, err := s.client.OpenCloudChat(ctx, request)
	if err != nil {
		return nil, err
	}
	if view == nil || strings.TrimSpace(view.Conversation.ID) == "" || (request.ConversationID != "" && view.Conversation.ID != request.ConversationID) {
		return nil, errors.New("server did not restore the requested cloud conversation")
	}
	s.view = *view
	if err := s.reconcile(); err != nil {
		return nil, err
	}
	if pending != nil && s.opts.ModelKey != "" && s.view.Conversation.ModelKey != s.opts.ModelKey {
		remaining, err := s.Pending()
		if err != nil {
			return nil, err
		}
		if remaining == nil {
			if err := s.SelectModel(ctx, s.opts.ModelKey); err != nil {
				return nil, err
			}
		}
	}
	return &s.view, nil
}

func (s *Session) Snapshot() protocol.CloudChatView { return s.view }

func (s *Session) Refresh(ctx context.Context) (*protocol.CloudConversation, error) {
	if s.view.Conversation.ID == "" {
		return nil, errors.New("cloud chat is not open")
	}
	value, err := s.client.CloudConversation(ctx, s.opts.LinkID, s.view.Conversation.ID)
	if err != nil {
		return nil, err
	}
	if value == nil || value.ID != s.view.Conversation.ID {
		return nil, errors.New("server returned a different cloud conversation")
	}
	s.view.Conversation = *value
	if err := s.reconcile(); err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Session) Pending() (*Pending, error) { return s.pendingStore.load() }

func (s *Session) SelectModel(ctx context.Context, model string) error {
	if _, err := s.Refresh(ctx); err != nil {
		return err
	}
	if err := s.canSend(); err != nil {
		return err
	}
	model = NormalizeModel(model)
	known := false
	for _, option := range s.view.Models {
		if option.ID == model {
			known = true
			break
		}
	}
	if !known {
		return errors.New("模型没有启用；使用 /models 查看服务器可用模型。")
	}
	value, err := s.client.SelectCloudModel(ctx, protocol.CloudChatModelReq{OriginLinkID: s.opts.LinkID, ConversationID: s.view.Conversation.ID, ModelKey: model})
	if err != nil {
		return err
	}
	if value == nil || value.ID != s.view.Conversation.ID || value.ModelKey != model {
		return errors.New("server did not confirm the selected model")
	}
	s.view.Conversation = *value
	return nil
}

func (s *Session) canSend() error {
	pending, err := s.pendingStore.load()
	if err != nil {
		return err
	}
	if pending != nil {
		return &PendingError{RequestID: pending.Request.RequestID}
	}
	for _, message := range s.view.Conversation.Messages {
		if message.Status == "pending" {
			return errors.New("手机或网页的当前回答还未完成，请等待后继续。")
		}
	}
	return nil
}

// Send 在联网前保存完整提问；一次调用只发送一次，不在失败后生成另一个请求。
func (s *Session) Send(ctx context.Context, content string) (string, error) {
	if strings.TrimSpace(content) == "" || !utf8.ValidString(content) || utf8.RuneCountInString(content) > 4000 {
		return "", errors.New("提问不能为空，且不能超过4000字。")
	}
	if _, err := s.Refresh(ctx); err != nil {
		return "", err
	}
	if err := s.canSend(); err != nil {
		return "", err
	}
	requestID, err := protocol.GenerateID("chat")
	if err != nil {
		return "", err
	}
	request := protocol.CloudChatSendReq{OriginLinkID: s.opts.LinkID, ConversationID: s.view.Conversation.ID, RequestID: requestID, Content: content, StudyID: s.view.Conversation.StudyID, ContextMode: s.view.Conversation.ContextMode, ModelKey: s.view.Conversation.ModelKey}
	pending := Pending{Version: 1, Request: request, CreatedAt: time.Now().UTC()}
	if err := s.pendingStore.reserve(pending); err != nil {
		return "", err
	}
	value, err := s.client.SendCloudMessage(ctx, request)
	if err != nil {
		return requestID, &PendingError{RequestID: requestID, Cause: err}
	}
	if value == nil || value.ID != request.ConversationID {
		return requestID, &PendingError{RequestID: requestID, Cause: errors.New("server returned a different cloud conversation")}
	}
	s.view.Conversation = *value
	if err := s.reconcile(); err != nil {
		return requestID, err
	}
	return requestID, nil
}

// Check 只查询请求状态，未找到结果也不重发或清除本机原提问。
func (s *Session) Check(ctx context.Context) (string, error) {
	pending, err := s.pendingStore.load()
	if err != nil {
		return "", err
	}
	if _, err := s.Refresh(ctx); err != nil {
		return "", err
	}
	if pending == nil {
		return "没有本机待核对请求。", nil
	}
	if message, found := resultFor(s.view.Conversation, pending.Request.RequestID); found {
		return fmt.Sprintf("请求 %s：%s。", pending.Request.RequestID, message.Status), nil
	}
	return fmt.Sprintf("请求 %s 尚未返回终态；原提问仍保留，没有重新发送。", pending.Request.RequestID), nil
}

// Retry 仅供用户显式执行 /retry；再次提交同一请求身份，模型、原文和主题均不可改写。
func (s *Session) Retry(ctx context.Context) (string, error) {
	pending, err := s.pendingStore.load()
	if err != nil {
		return "", err
	}
	if pending == nil {
		return "", errors.New("没有待核对提问；/retry 不会创建新的提问。")
	}
	if _, err := s.Refresh(ctx); err != nil {
		return pending.Request.RequestID, err
	}
	if message, found := resultFor(s.view.Conversation, pending.Request.RequestID); found {
		if message.Status == "pending" {
			return pending.Request.RequestID, &PendingError{RequestID: pending.Request.RequestID}
		}
		return pending.Request.RequestID, nil
	}
	value, err := s.client.SendCloudMessage(ctx, pending.Request)
	if err != nil {
		return pending.Request.RequestID, &PendingError{RequestID: pending.Request.RequestID, Cause: err}
	}
	if value == nil || value.ID != pending.Request.ConversationID {
		return pending.Request.RequestID, &PendingError{RequestID: pending.Request.RequestID, Cause: errors.New("server returned a different cloud conversation")}
	}
	s.view.Conversation = *value
	return pending.Request.RequestID, s.reconcile()
}

func resultFor(value protocol.CloudConversation, requestID string) (protocol.CloudMessage, bool) {
	for _, message := range value.Messages {
		if message.Role == "assistant" && (message.ClientRequestID == requestID || message.ID == requestID+"-a") {
			return message, true
		}
	}
	return protocol.CloudMessage{}, false
}

func (s *Session) reconcile() error {
	pending, err := s.pendingStore.load()
	if err != nil || pending == nil {
		return err
	}
	if pending.Request.ConversationID != s.view.Conversation.ID {
		return errors.New("pending request belongs to a different cloud conversation")
	}
	message, found := resultFor(s.view.Conversation, pending.Request.RequestID)
	if !found || (message.Status != "completed" && message.Status != "failed") {
		return nil
	}
	return s.pendingStore.complete(pending.Request.RequestID)
}
