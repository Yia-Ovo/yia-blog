package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubWebSearchRepo struct {
	mu      sync.Mutex
	queries []string
	results []do.AIWebSearchResult
	err     error
}

func (r *stubWebSearchRepo) Search(_ context.Context, query string, _ int) ([]do.AIWebSearchResult, error) {
	r.mu.Lock()
	r.queries = append(r.queries, query)
	res, err := r.results, r.err
	r.mu.Unlock()
	return res, err
}

func (r *stubWebSearchRepo) recordedQueries() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.queries...)
}

type captureModelRepo struct {
	mu           sync.Mutex
	instructions string
	contextText  string
	reply        string
}

func (m *captureModelRepo) Reply(_ context.Context, instructions string, messages []do.AIModelMessage) (string, error) {
	m.mu.Lock()
	m.instructions = instructions
	if len(messages) > 0 {
		m.contextText = messages[0].Content
	}
	ans := m.reply
	m.mu.Unlock()
	return ans, nil
}

func (m *captureModelRepo) snapshot() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.instructions, m.contextText
}

func waitAIConversationCompleted(t *testing.T, app *AIAppService, conversationID string, msgIndex int) *do.AIConversation {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		view, err := app.Conversation(context.Background(), 1, conversationID)
		if err != nil {
			t.Fatal(err)
		}
		if len(view.Messages) > msgIndex && view.Messages[msgIndex].Status != consts.AIStatusPending {
			res := &do.AIConversation{ID: view.ID}
			for _, m := range view.Messages {
				dm := do.AIMessage{ID: m.ID, Role: m.Role, Content: m.Content, Status: m.Status}
				for _, s := range m.Sources {
					dm.Sources = append(dm.Sources, do.AISource{Path: s.Path, Line: s.Line, UpdatedAt: s.UpdatedAt, Excerpt: s.Excerpt})
				}
				res.Messages = append(res.Messages, dm)
			}
			return res
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for conversation %s message %d", conversationID, msgIndex)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func boolPtr(v bool) *bool { return &v }

func TestAIWebSearchInjectsPublicSourcesDegradesGracefullyAndSupportsOfflineBridge(t *testing.T) {
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	imports := infrarepo.NewAIImportFileRepo(t.TempDir())
	bridgeRepo := infrarepo.NewAIBridgeFileRepo(t.TempDir())
	model := &captureModelRepo{reply: "根据最新公开资料，Go 1.25 已发布。"}
	search := &stubWebSearchRepo{
		results: []do.AIWebSearchResult{
			{Title: "Private", URL: "http://127.0.0.1/secret", Snippet: "blocked"},
			{Title: "Go Releases", URL: "https://go.dev/doc/devel/release", Snippet: "Go 1.25 release highlights."},
		},
	}
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, states, aiTestKnowledge{}, model, true, "gpt-6.1-sol", 50, imports)
	app.ConfigureBridge(bridgeRepo)

	// 未装配搜索仓储时 Overview 返回 false。
	ov, err := app.Overview(context.Background(), 1)
	if err != nil || ov.WebSearchEnabled {
		t.Fatalf("expected web_search_enabled=false before configure, got ov=%+v err=%v", ov, err)
	}
	app.ConfigureWebSearch(search, 5)
	ov, err = app.Overview(context.Background(), 1)
	if err != nil || !ov.WebSearchEnabled {
		t.Fatalf("expected web_search_enabled=true after configure, got ov=%+v err=%v", ov, err)
	}
	if err := app.SetMemory(context.Background(), 1, "PRIVATE_SECRET_MEMORY_DO_NOT_LEAK", consts.AIContextProject); err != nil {
		t.Fatal(err)
	}

	// 1. 网页聊天默认智能联网（WebSearch 为 nil）：只发用户问题，不泄露私有记忆，保留公开来源并过滤内网链接。
	if _, err := app.Send(context.Background(), AISendCommand{
		AdminID: 1, ConversationID: "web-search-conv-001", RequestID: "web-search-req-0001",
		Content: "查一下 Go 1.25 新特性", ContextMode: consts.AIContextGeneral,
	}); err != nil {
		t.Fatal(err)
	}
	conv := waitAIConversationCompleted(t, app, "web-search-conv-001", 1)
	if conv.Messages[1].Status != consts.AIStatusCompleted {
		t.Fatalf("expected completed answer, got %+v", conv.Messages[1])
	}
	if len(conv.Messages[1].Sources) != 1 || conv.Messages[1].Sources[0].Path != "https://go.dev/doc/devel/release" {
		t.Fatalf("expected single clean web source, got %+v", conv.Messages[1].Sources)
	}
	queries := search.recordedQueries()
	if len(queries) != 1 || strings.Contains(queries[0], "PRIVATE_SECRET_MEMORY") {
		t.Fatalf("unexpected search queries: %+v", queries)
	}
	instr, ctxText := model.snapshot()
	if !strings.Contains(instr, "本轮已启用联网搜索") || !strings.Contains(ctxText, "https://go.dev/doc/devel/release") || strings.Contains(ctxText, "127.0.0.1") {
		t.Fatalf("unexpected model prompt: instr=%q ctx=%q", instr, ctxText)
	}

	// 2. 显式开启联网但搜索失败时不中断回答，模型收到明确降级提示。
	search.err = errors.New("upstream search timeout")
	if _, err := app.Send(context.Background(), AISendCommand{
		AdminID: 1, ConversationID: "web-search-conv-002", RequestID: "web-search-req-0002",
		Content: "今天最新新闻是什么", ContextMode: consts.AIContextGeneral, WebSearch: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	conv = waitAIConversationCompleted(t, app, "web-search-conv-002", 1)
	if conv.Messages[1].Status != consts.AIStatusCompleted {
		t.Fatalf("search failure should not fail model reply: %+v", conv.Messages[1])
	}
	_, ctxText = model.snapshot()
	if !strings.Contains(ctxText, "本轮联网检索暂不可用") {
		t.Fatalf("missing degradation hint in context: %q", ctxText)
	}

	// 2b. 默认智能联网模式跳过极短口令（如“继续”）以及显式关闭（false），不发无效外部请求。
	search.err = nil
	if _, err := app.Send(context.Background(), AISendCommand{
		AdminID: 1, ConversationID: "web-search-conv-003", RequestID: "web-search-req-0003",
		Content: "继续", ContextMode: consts.AIContextGeneral,
	}); err != nil {
		t.Fatal(err)
	}
	_ = waitAIConversationCompleted(t, app, "web-search-conv-003", 1)
	if _, err := app.Send(context.Background(), AISendCommand{
		AdminID: 1, ConversationID: "web-search-conv-004", RequestID: "web-search-req-0004",
		Content: "查一下 Go 1.25 发布说明", ContextMode: consts.AIContextGeneral, WebSearch: boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}
	_ = waitAIConversationCompleted(t, app, "web-search-conv-004", 1)
	if len(search.recordedQueries()) != 2 {
		t.Fatalf("expected short reply and explicit false to skip search, got queries=%+v", search.recordedQueries())
	}

	// 3. PC 离线时通过 SendBridgeCommand 走云端 API 回答，也支持联网搜索。
	search.err = nil
	ctx := context.Background()
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	device, err := app.RegisterBridge(ctx, pair.Code, "PC")
	if err != nil {
		t.Fatal(err)
	}
	threadID := "offline-web-thread-1"
	if err := app.SyncBridgeThread(ctx, device.Token, do.AIImportedThread{
		ID: threadID, Title: "Offline Search", Workspace: "yia-blog", UpdatedAt: time.Now(),
		Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(),
		Messages: []do.AIMessage{{ID: "u1", Role: consts.AIRoleUser, Content: "hello"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := bridgeRepo.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Device.LastSeen = time.Now().Add(-time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	job, err := app.SendBridgeCommand(ctx, AIBridgeSendCommand{
		AdminID: 1, RequestID: "offline-web-req-0001", ThreadID: threadID,
		Content: "联网查 Go 1.25 发布说明",
	})
	if err != nil || job.Executor != consts.AIBridgeExecutorAPI {
		t.Fatalf("expected offline API routing, got job=%+v err=%v", job, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		view, err := app.Bridge(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(view.Jobs) == 1 && view.Jobs[0].Status == consts.AIBridgeCompleted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for offline bridge web search job: %+v", view.Jobs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(search.recordedQueries()) != 3 {
		t.Fatalf("expected 3 total search calls including offline bridge, got %d", len(search.recordedQueries()))
	}
}
