package cloudchat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"yia-link/internal/client"
	"yia-link/internal/protocol"
)

type fakeCloud struct {
	mu           sync.Mutex
	conversation protocol.CloudConversation
	sends        []protocol.CloudChatSendReq
	openModels   []string
	modelCalls   int
	failFirst    bool
	complete     bool
}

func newFakeCloud() *fakeCloud {
	return &fakeCloud{conversation: protocol.CloudConversation{ID: "cloud_conversation_0001", Title: "共享刷题", ContextMode: "project", StudyID: "project:training", ModelKey: "sol"}, complete: true}
}

func (f *fakeCloud) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer synthetic-cloud-device" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/api/blog/v1/device/ai/chat/open":
		var request protocol.CloudChatOpenReq
		_ = json.NewDecoder(r.Body).Decode(&request)
		f.openModels = append(f.openModels, request.ModelKey)
		if request.ModelKey != "" {
			f.conversation.ModelKey = request.ModelKey
		}
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudChatView]{Code: 200, Data: protocol.CloudChatView{Conversation: f.conversation, Models: []protocol.CloudModelOption{{ID: "sol", Name: "Sol", Model: "gpt-6.1-sol"}, {ID: "cc", Name: "CC", Model: "registered-cc"}, {ID: "gemini", Name: "Neon", Model: "registered-neon"}, {ID: "future-model", Name: "Future", Model: "future-provider-model"}}}})
	case "/api/blog/v1/device/ai/chat/conversation":
		if r.URL.Query().Get("id") != f.conversation.ID {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudConversation]{Code: 200, Data: f.conversation})
	case "/api/blog/v1/device/ai/chat/model":
		var request protocol.CloudChatModelReq
		_ = json.NewDecoder(r.Body).Decode(&request)
		f.modelCalls++
		f.conversation.ModelKey = request.ModelKey
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudConversation]{Code: 200, Data: f.conversation})
	case "/api/blog/v1/device/ai/chat/send":
		var request protocol.CloudChatSendReq
		_ = json.NewDecoder(r.Body).Decode(&request)
		f.sends = append(f.sends, request)
		if f.failFirst && len(f.sends) == 1 {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{Code: 500, Msg: "synthetic lost receipt"})
			return
		}
		f.answer(request)
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudConversation]{Code: 200, Data: f.conversation})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeCloud) answer(request protocol.CloudChatSendReq) {
	status, content := "pending", ""
	if f.complete {
		status, content = "completed", "完整批改\nA.第一选项\nB.最后选项与批改结尾"
	}
	f.conversation.Messages = append(f.conversation.Messages, protocol.CloudMessage{ID: request.RequestID + "-u", Role: "user", Content: request.Content, Status: "completed"}, protocol.CloudMessage{ID: request.RequestID + "-a", Role: "assistant", Content: content, Status: status, ModelKey: request.ModelKey})
}

func newSession(t *testing.T, server *httptest.Server, stateDir, model string) *Session {
	t.Helper()
	api, err := client.NewHTTPClient(server.URL, "synthetic-cloud-device", nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := New(api, Options{StateDir: stateDir, LinkID: "link_0123456789abcdef", StudyID: "training", ModelKey: model, PollInterval: 5 * time.Millisecond, WaitTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestCloudChatTwoTerminalsShareModelAndFullOriginalAnswer(t *testing.T) {
	fake := newFakeCloud()
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	dir := t.TempDir()
	first := newSession(t, server, dir, "sol")
	second := newSession(t, server, dir, "")
	if first.Snapshot().Conversation.ID != second.Snapshot().Conversation.ID {
		t.Fatal("opened a fork")
	}
	if err := first.SelectModel(context.Background(), "future-model"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if second.Snapshot().Conversation.ModelKey != "future-model" {
		t.Fatal("model choice did not sync")
	}
	var output, diagnostic bytes.Buffer
	if err := second.SendAndWait(context.Background(), "  第165题\nA.完整选项\n我的原答B  ", &output, &diagnostic); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Future · future-provider-model") || !strings.Contains(output.String(), "最后选项与批改结尾") {
		t.Fatalf("wrong actual model or clipped answer: %s", output.String())
	}
	if _, err := first.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(first.Snapshot().Conversation.Messages) != 2 || first.Snapshot().Conversation.Messages[0].Content != "  第165题\nA.完整选项\n我的原答B  " {
		t.Fatal("original question did not sync")
	}
	if pending, err := first.Pending(); err != nil || pending != nil {
		t.Fatalf("confirmed question remains pending: %+v %v", pending, err)
	}
}

func TestCloudChatLegacyStyleCommandCannotSwitchOrSend(t *testing.T) {
	t.Setenv("YIA_CLI_STYLE", "clean")
	fake := newFakeCloud()
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	var output, diagnostic bytes.Buffer
	if err := session.RunInteractive(context.Background(), strings.NewReader("/style\n/style clean\n/help\n/exit\n"), &output, &diagnostic); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), "排版固定为冰青，与网页一致。") != 2 || strings.Contains(output.String(), "/style") || diagnostic.Len() != 0 {
		t.Fatalf("style must be fixed and omitted from help: output=%q diagnostic=%q", output.String(), diagnostic.String())
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.modelCalls != 0 || len(fake.sends) != 0 || fake.conversation.ModelKey != "sol" {
		t.Fatal("legacy presentation command changed a model or created a message")
	}
}

func TestCloudChatLostReceiptBlocksNewSendAndModelChangeWithoutReplay(t *testing.T) {
	fake := newFakeCloud()
	fake.failFirst = true
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	dir := t.TempDir()
	session := newSession(t, server, dir, "sol")
	requestID, err := session.Send(context.Background(), "完整原提问")
	var uncertain *PendingError
	if !errors.As(err, &uncertain) || requestID == "" {
		t.Fatalf("missing pending identity: %v", err)
	}
	if _, err := session.Send(context.Background(), "不应发送的新题"); err == nil {
		t.Fatal("new input bypassed pending gate")
	}
	if err := session.SelectModel(context.Background(), "cc"); err == nil {
		t.Fatal("model changed with unknown request")
	}
	reopened := newSession(t, server, dir, "cc")
	if reopened.Snapshot().Conversation.ModelKey != "sol" {
		t.Fatal("reopen changed pending model")
	}
	if message, err := reopened.Check(context.Background()); err != nil || !strings.Contains(message, requestID) {
		t.Fatalf("missing read-only reconciliation: %s %v", message, err)
	}
	fake.mu.Lock()
	if len(fake.sends) != 1 || fake.modelCalls != 0 || fake.openModels[len(fake.openModels)-1] != "" {
		t.Fatal("read-only reconnect replayed or changed model")
	}
	fake.answer(fake.sends[0])
	fake.mu.Unlock()
	if _, err := reopened.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pending, err := reopened.Pending(); err != nil || pending != nil {
		t.Fatalf("confirmed answer did not release pending gate: %+v %v", pending, err)
	}
}

func TestCloudChatExplicitRetryUsesExactlyOriginalRequest(t *testing.T) {
	fake := newFakeCloud()
	fake.failFirst = true
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	id, _ := session.Send(context.Background(), "原题和原答全文")
	retriedID, err := session.Retry(context.Background())
	if err != nil || retriedID != id {
		t.Fatalf("retry changed identity: %s %v", retriedID, err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.sends) != 2 || fake.sends[0] != fake.sends[1] {
		t.Fatal("retry modified the original payload")
	}
}

func TestCloudChatWaitTimeoutKeepsQuestionAndNeverResends(t *testing.T) {
	fake := newFakeCloud()
	fake.complete = false
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	var output bytes.Buffer
	err := session.SendAndWait(context.Background(), "等待批改的完整原答", &output, io.Discard)
	var pendingError *PendingError
	if !errors.As(err, &pendingError) {
		t.Fatalf("timeout lost pending status: %v", err)
	}
	pending, err := session.Pending()
	if err != nil || pending == nil || pending.Request.Content != "等待批改的完整原答" {
		t.Fatal("timeout discarded original input")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.sends) != 1 {
		t.Fatal("timeout replayed input")
	}
}

type lockedOutput struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *lockedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}
func (b *lockedOutput) text() string { b.mu.Lock(); defer b.mu.Unlock(); return b.Buffer.String() }

func TestCloudChatInteractiveShowsMobileMessagesAndExitCancels(t *testing.T) {
	fake := newFakeCloud()
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	reader, writer := io.Pipe()
	defer writer.Close()
	output := &lockedOutput{}
	done := make(chan error, 1)
	go func() { done <- session.RunInteractive(context.Background(), reader, output, io.Discard) }()
	fake.mu.Lock()
	fake.conversation.Messages = append(fake.conversation.Messages, protocol.CloudMessage{ID: "mobile-original-u", Role: "user", Content: "手机原答"}, protocol.CloudMessage{ID: "mobile-original-a", Role: "assistant", Content: "手机批改原文最后一段", Status: "completed", ModelKey: "sol"})
	fake.mu.Unlock()
	deadline := time.After(time.Second)
	for !strings.Contains(output.text(), "手机批改原文最后一段") {
		select {
		case <-deadline:
			t.Fatal("mobile message never appeared")
		case <-time.After(5 * time.Millisecond):
		}
	}
	_, _ = io.WriteString(writer, "/exit\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("exit left interactive loop running")
	}
	if strings.Count(output.text(), "手机批改原文最后一段") != 1 {
		t.Fatal("polling duplicated mobile answer")
	}
}

func TestCloudChatInteractiveCancellationClosesBlockedInput(t *testing.T) {
	fake := newFakeCloud()
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- session.RunInteractive(ctx, reader, io.Discard, io.Discard) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not stop terminal")
	}
	if _, err := writer.Write([]byte("after cancellation")); err == nil {
		t.Fatal("blocked input was not closed")
	}
}

func TestCloudChatStreamAndPollingRenderAnswerOnceAndFillLostTail(t *testing.T) {
	fake := newFakeCloud()
	ready := make(chan struct{})
	start := make(chan struct{})
	streamClosed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/blog/v1/device/ai/chat/events" {
			fake.serve(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		write := func(kind string, value any) {
			raw, _ := json.Marshal(value)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, raw)
			w.(http.Flusher).Flush()
		}
		write("snapshot", protocol.CloudStreamSnapshot{ConversationID: fake.conversation.ID})
		close(ready)
		select {
		case <-start:
		case <-r.Context().Done():
			close(streamClosed)
			return
		}
		write("status", protocol.CloudStreamEvent{Type: "status", ConversationID: fake.conversation.ID, RequestID: "stream_request_0001", ModelKey: "sol", Message: "正在回答"})
		write("delta", protocol.CloudStreamEvent{Type: "delta", ConversationID: fake.conversation.ID, RequestID: "stream_request_0001", ModelKey: "sol", Delta: "实时第一句\n实时第二句\n"})
		fake.mu.Lock()
		fake.conversation.Messages = []protocol.CloudMessage{{ID: "stream_request_0001-u", Role: "user", Content: "手机原题", Status: "completed"}, {ID: "stream_request_0001-a", Role: "assistant", Content: "实时第一句\n实时第二句\n服务器补齐尾段", Status: "completed", ModelKey: "sol"}}
		fake.mu.Unlock()
		// 断流后只读轮询必须补齐服务器尾段，不能重印前两句。
		close(streamClosed)
	}))
	defer server.Close()
	session := newSession(t, server, t.TempDir(), "sol")
	reader, writer := io.Pipe()
	defer writer.Close()
	output := &lockedOutput{}
	done := make(chan error, 1)
	go func() { done <- session.RunInteractive(context.Background(), reader, output, io.Discard) }()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("stream did not connect")
	}
	close(start)
	deadline := time.After(time.Second)
	for !strings.Contains(output.text(), "服务器补齐尾段") {
		select {
		case <-deadline:
			t.Fatalf("lost tail was not filled: %s", output.text())
		case <-time.After(5 * time.Millisecond):
		}
	}
	_, _ = io.WriteString(writer, "/exit\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stream exit hung")
	}
	select {
	case <-streamClosed:
	case <-time.After(time.Second):
		t.Fatal("stream did not close")
	}
	for _, fragment := range []string{"实时第一句", "实时第二句", "服务器补齐尾段"} {
		if strings.Count(output.text(), fragment) != 1 {
			t.Fatalf("duplicated body %s: %s", fragment, output.text())
		}
	}
}
