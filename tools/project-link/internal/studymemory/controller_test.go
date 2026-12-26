package studymemory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type memoryAPI struct {
	snapshot                       protocol.StudySnapshot
	getCalls, saveCalls, turnCalls int
	request                        protocol.SaveStudyReq
	turnRequests                   []protocol.SaveStudyTurnReq
	turnError                      error
	getError                       error
	saveAfterError                 error
	savedRequests                  map[string]protocol.SaveStudyReq
}

func (a *memoryAPI) Study(context.Context, string, string) (*protocol.StudySnapshot, error) {
	a.getCalls++
	if a.getError != nil {
		return nil, a.getError
	}
	value := a.snapshot
	return &value, nil
}
func (a *memoryAPI) SaveStudy(_ context.Context, request protocol.SaveStudyReq) (*protocol.StudySnapshot, error) {
	a.saveCalls++
	a.request = request
	if previous, ok := a.savedRequests[request.RequestID]; ok {
		if previous != request {
			return nil, errors.New("same checkpoint changed")
		}
		return &a.snapshot, nil
	}
	if a.savedRequests == nil {
		a.savedRequests = map[string]protocol.SaveStudyReq{}
	}
	a.savedRequests[request.RequestID] = request
	a.snapshot.Revision++
	a.snapshot.Summary = request.Summary
	a.snapshot.Progress = request.Progress
	a.snapshot.PendingQuestion = request.PendingQuestion
	if a.saveAfterError != nil {
		return nil, a.saveAfterError
	}
	return &a.snapshot, nil
}
func (a *memoryAPI) SaveStudyTurn(_ context.Context, request protocol.SaveStudyTurnReq) (*protocol.StudySnapshot, error) {
	a.turnCalls++
	a.turnRequests = append(a.turnRequests, request)
	if a.turnError != nil {
		return nil, a.turnError
	}
	value := a.snapshot
	if request.ExpectedRevision < a.snapshot.Revision {
		value.ArchivedOnly = true
		return &value, nil
	}
	a.snapshot.Revision++
	return &a.snapshot, nil
}

func studyFixture(t *testing.T) (state.Binding, *memoryAPI, *Controller) {
	t.Helper()
	b := state.Binding{LocalRoot: t.TempDir(), ProjectID: "yia-blog", LinkID: "lnk_0123456789abcdef", NativeSessionID: "native_session_01234567"}
	a := &memoryAPI{snapshot: protocol.StudySnapshot{OriginLinkID: b.LinkID, ProjectID: b.ProjectID, StudyID: "yia-blog:" + protocol.DefaultStudyTopic, UpdatedAt: time.Now().UTC()}}
	return b, a, New(a, "synthetic-device-token")
}

func writeSeed(t *testing.T, b state.Binding) {
	t.Helper()
	base := filepath.Join(b.LocalRoot, ".private", "06-求职简历", "广西公安AI职位备考")
	if err := os.MkdirAll(filepath.Join(base, "训练历史"), 0700); err != nil {
		t.Fatal(err)
	}
	value := map[string]any{"version": 1, "link_id": b.LinkID, "source_native_session_id": "source_native_123456", "target_model": "gpt-6.1-sol", "memory": "已批改164题，165—167待答。"}
	raw, _ := json.Marshal(value)
	files := map[string][]byte{"公考长期记忆.json": raw, "当前待答题-165-167.md": []byte("第165题待答"), filepath.Join("训练历史", "yia-chat-source_native_123456.jsonl"): []byte("{\"role\":\"user\",\"content\":\"训练历史\"}\n"), filepath.Join("训练历史", "学习记录-41-164.json"): []byte("[]")}
	for name, raw := range files {
		if err := os.WriteFile(filepath.Join(base, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStudyMemoryKeywordSeedsCloudAndConfirmsDurableVersion(t *testing.T) {
	b, a, c := studyFixture(t)
	writeSeed(t, b)
	message, handled, err := c.SaveCommand(context.Background(), b, protocol.InputView{RequestID: "req_memory_0123456789", Content: "  长期记忆化\n"})
	if err != nil || !handled || !strings.Contains(message, "版本 1") {
		t.Fatalf("result=%q handled=%v err=%v", message, handled, err)
	}
	if a.saveCalls != 1 || a.request.ExpectedRevision != 0 || !strings.Contains(a.request.Summary, "164") || !strings.Contains(a.request.Archive, "训练历史") {
		t.Fatalf("seed not preserved: %+v", a.request)
	}
	if !c.Active(b) {
		t.Fatal("confirmed cloud state was not cached")
	}
}

func TestStudyMemoryReturningPCDoesNotOverwriteNewerPhoneProgress(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 9
	a.snapshot.Summary = "已练到200题"
	a.snapshot.PendingQuestion = "201题待答"
	_, handled, err := c.SaveCommand(context.Background(), b, protocol.InputView{RequestID: "req_memory_0123456789", Content: "长期记忆化"})
	if err != nil || !handled {
		t.Fatal(err)
	}
	if a.request.ExpectedRevision != 9 || a.request.Summary != "已练到200题" || a.request.PendingQuestion != "201题待答" {
		t.Fatalf("phone state overwritten: %+v", a.request)
	}
}

func TestStudyMemoryQuotedWordAndAttachmentsDoNotTrigger(t *testing.T) {
	b, a, c := studyFixture(t)
	for _, input := range []protocol.InputView{{Content: "`长期记忆化`"}, {Content: "请解释长期记忆化"}, {Content: "长期记忆化", AttachmentIDs: []string{"att_0123456789abcdef"}}} {
		_, handled, err := c.SaveCommand(context.Background(), b, input)
		if handled || err != nil {
			t.Fatalf("unexpected command: %+v", input)
		}
	}
	if a.getCalls != 0 || a.saveCalls != 0 {
		t.Fatal("reference text caused cloud side effects")
	}
}

func TestStudyMemoryCrossProjectSnapshotRejected(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.ProjectID = "other-project"
	if _, err := c.Refresh(context.Background(), b); err == nil {
		t.Fatal("foreign project accepted")
	}
	if c.Active(b) {
		t.Fatal("foreign state was cached")
	}
}

func TestStudyMemoryFailedSyncReplaysOnlyArchiveNotModel(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 1
	if _, err := c.Refresh(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	a.turnError = errors.New("synthetic network loss")
	input := protocol.InputView{RequestID: "req_turn_0123456789ab", Content: "第165题答案A"}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	if err := c.RecordTurn(context.Background(), b, input, "历史批改与下一题"); err == nil {
		t.Fatal("lost archive receipt was hidden")
	}
	a.turnError = nil
	if _, err := c.Refresh(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	if a.turnCalls != 2 || len(a.turnRequests) != 2 || a.turnRequests[0] != a.turnRequests[1] {
		t.Fatal("archive retry changed the original turn")
	}
	if a.saveCalls != 0 {
		t.Fatal("archive retry incorrectly saved a new checkpoint")
	}
	entries, err := os.ReadDir(filepath.Join(b.LocalRoot, c.directory(b), "outbox"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("confirmed archive remains pending: %v", err)
	}
}

func TestStudyMemoryLatePCUsesOriginalRevisionAndConfirmsArchiveOnly(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 4
	a.snapshot.PendingQuestion = "165待答"
	input := protocol.InputView{RequestID: "req_late_0123456789ab", Content: "第165题答案A"}
	prepared, err := c.PrepareInput(context.Background(), b, input)
	if err != nil || prepared.Revision != 4 {
		t.Fatalf("prepare: %+v %v", prepared, err)
	}
	a.snapshot.Revision = 5
	a.snapshot.PendingQuestion = "手机已答，168待答"
	// 同一请求只能读取最初版本，不能在执行或重连后升级。
	again, err := c.PrepareInput(context.Background(), b, input)
	if err != nil || again.Revision != 4 || again.PendingQuestion != "165待答" {
		t.Fatalf("base changed: %+v %v", again, err)
	}
	err = c.RecordTurn(context.Background(), b, input, "电脑旧批改")
	var archived *ArchiveOnlyError
	if !errors.As(err, &archived) {
		t.Fatalf("missing confirmed archive warning: %v", err)
	}
	if a.turnRequests[0].ExpectedRevision != 4 || a.snapshot.Revision != 5 || a.snapshot.PendingQuestion != "手机已答，168待答" {
		t.Fatal("late PC overwrote phone")
	}
	entries, err := os.ReadDir(filepath.Join(b.LocalRoot, c.directory(b), "outbox"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("confirmed archive pending: %v", err)
	}
}

func TestStudyMemoryPreparationSeedsVerifiedHistoryBeforeModel(t *testing.T) {
	b, a, c := studyFixture(t)
	writeSeed(t, b)
	input := protocol.InputView{RequestID: "req_seed_0123456789ab", Content: "继续165题"}
	snapshot, err := c.PrepareInput(context.Background(), b, input)
	if err != nil || snapshot.Revision != 1 || a.saveCalls != 1 || !strings.Contains(a.request.Archive, "训练历史") {
		t.Fatalf("not initialized: %+v %v", snapshot, err)
	}
	if err := c.RecordTurn(context.Background(), b, input, "批改165"); err != nil {
		t.Fatal(err)
	}
	if a.turnRequests[0].ExpectedRevision != 1 {
		t.Fatal("seed revision not used")
	}
}

func TestStudyMemoryReturningPCArchivesOriginalHistoryWithoutReset(t *testing.T) {
	b, a, c := studyFixture(t)
	writeSeed(t, b)
	a.snapshot.Revision = 9
	a.snapshot.Summary = "手机进度200"
	a.snapshot.PendingQuestion = "201待答"
	_, _, err := c.SaveCommand(context.Background(), b, protocol.InputView{RequestID: "req_save_0123456789ab", Content: "长期记忆化"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.request.Archive, "训练历史") || a.request.Summary != "手机进度200" || a.request.PendingQuestion != "201待答" {
		t.Fatal("history lost or phone reset")
	}
}

func TestStudyMemoryPreparationFailureAndChangedInputDoNotSubmitTurn(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 2
	input := protocol.InputView{RequestID: "req_prepare_01234567", Content: "165答案A"}
	a.getError = errors.New("synthetic offline")
	if _, err := c.PrepareInput(context.Background(), b, input); err == nil {
		t.Fatal("unknown server version accepted")
	}
	if err := c.RecordTurn(context.Background(), b, input, "批改"); err == nil || a.turnCalls != 0 {
		t.Fatal("unprepared answer submitted")
	}
	a.getError = nil
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	input.Content = "166答案B"
	if _, err := c.PrepareInput(context.Background(), b, input); err == nil {
		t.Fatal("request identity reused with another input")
	}
}

func TestStudyMemoryConfirmedSaveCacheFailureHasPersistedMeaning(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 2
	input := protocol.InputView{RequestID: "req_cached_0123456789", Content: "165答案A"}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(b.LocalRoot, c.directory(b), "current.json")
	if err := os.WriteFile(path, []byte("invalid cache"), 0600); err != nil {
		t.Fatal(err)
	}
	err := c.RecordTurn(context.Background(), b, input, "已答")
	var persisted *PersistedError
	if !errors.As(err, &persisted) || a.turnCalls != 1 {
		t.Fatalf("wrong receipt: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(b.LocalRoot, c.directory(b), "outbox"))
	if err != nil || len(entries) != 0 {
		t.Fatal("confirmed turn left pending")
	}
}

func TestStudyMemoryCacheDoesNotRollBackOrCrossCredentials(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 5
	if err := c.cache(b, &a.snapshot); err != nil {
		t.Fatal(err)
	}
	older := a.snapshot
	older.Revision = 3
	if err := c.cache(b, &older); err != nil {
		t.Fatal(err)
	}
	current, err := c.Cached(b)
	if err != nil || current.Revision != 5 {
		t.Fatalf("cache rolled back: %+v %v", current, err)
	}
	if _, err := New(a, "different-synthetic-token").Cached(b); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("credential cache leaked: %v", err)
	}
}

func TestStudyMemoryReferenceKeepsNewestTurns(t *testing.T) {
	snapshot := &protocol.StudySnapshot{Summary: strings.Repeat("摘", 4000), PendingQuestion: strings.Repeat("题", 6000)}
	for i := 0; i < 7; i++ {
		snapshot.RecentTurns = append(snapshot.RecentTurns, protocol.StudyTurn{Question: strings.Repeat("问", 600), Answer: strings.Repeat("答", 1500)})
	}
	snapshot.RecentTurns[6].Answer = "第201题待答，最新进度"
	if text := Reference(snapshot, false); !strings.Contains(text, "第201题") || strings.Contains(text, "本次服务器状态未核验") {
		t.Fatal("newest turn was lost")
	}
}
