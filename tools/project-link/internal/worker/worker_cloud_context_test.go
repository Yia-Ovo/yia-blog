package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

func referenceTestBinding() state.Binding {
	return state.Binding{LinkID: "lnk_reference000001", InstanceID: "inst_reference00001", Enabled: true, Engine: protocol.EngineCC, SwitchEpoch: 1, NativeSessionID: "reference-session"}
}

func TestWorkerInputReferenceChangesEpochAndPreservesUserInput(t *testing.T) {
	b := referenceTestBinding()
	exec := &serialSpyExecutor{}
	cli := &serialCheckClient{}
	text, digest := "学习订正一", "full-snapshot-1"
	var refreshErr error
	calls := 0
	var w *Worker
	var err error
	w, err = New(Config{Binding: b, Client: cli, Executor: exec, InputReference: func(ctx context.Context, binding state.Binding) (string, string, error) {
		// 锁外回调可访问状态；常驻引擎无需 SessionStart。
		_, _, _ = w.Snapshot()
		calls++
		return text, digest, refreshErr
	}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(n int, wantReference string) {
		t.Helper()
		original := fmt.Sprintf("真实用户输入%d", n)
		task := claimedTask{input: protocol.InputView{RequestID: fmt.Sprintf("req_reference_%06d", n), Content: original, Source: protocol.SourceMobile, Sequence: uint64(n)}, epoch: w.binding.SwitchEpoch, lease: "test-lease"}
		w.executeClaimedTask(context.Background(), task)
		if task.input.Content != original {
			t.Fatal("original input changed")
		}
		exec.mu.Lock()
		received := exec.order[len(exec.order)-1]
		exec.mu.Unlock()
		if !strings.HasSuffix(received, original) || strings.Count(received, original) != 1 {
			t.Fatalf("user input changed or replayed: %q", received)
		}
		if wantReference == "" && received != original {
			t.Fatalf("same snapshot reinjected: %q", received)
		}
		if wantReference != "" && !strings.Contains(received, wantReference) {
			t.Fatalf("reference missing %q: %q", wantReference, received)
		}
	}
	run(1, "学习订正一")
	run(2, "")
	text, digest = "最新学习订正", "full-snapshot-2"
	run(3, "最新学习订正")
	w.mu.Lock()
	w.binding.SwitchEpoch = 2
	w.mu.Unlock()
	run(4, "最新学习订正")
	refreshErr = errors.New("synthetic offline")
	run(5, "本次云端资料暂不可核验")
	exec.mu.Lock()
	failed := exec.order[len(exec.order)-1]
	exec.mu.Unlock()
	if !strings.Contains(failed, "最新学习订正") {
		t.Fatal("failed refresh lost cached context")
	}
	run(6, "")
	refreshErr = nil
	run(7, "最新学习订正")
	if calls != 7 {
		t.Fatalf("callback calls=%d", calls)
	}
	if len(cli.reportReqs) != 14 {
		t.Fatalf("old tasks replayed or missing report: %d", len(cli.reportReqs))
	}
}

func TestWorkerInputReferenceUnknownResultBlocksClaimAndRefresh(t *testing.T) {
	b := referenceTestBinding()
	b.RecoveryRequestID = "req_unknown_000001"
	cli := &serialCheckClient{mobileQueue: []protocol.InputView{{Content: "queued"}}}
	calls := 0
	w, err := New(Config{Binding: b, Client: cli, Executor: &serialSpyExecutor{}, InputReference: func(context.Context, state.Binding) (string, string, error) {
		calls++
		return "reference", "digest", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan claimedTask, 1)
	w.tryDispatchOnce(context.Background(), ch)
	if len(ch) != 0 || calls != 0 || len(cli.mobileQueue) != 1 {
		t.Fatal("unknown result block bypassed")
	}
	if _, err := w.SubmitTerminalInput(context.Background(), "new input"); err == nil {
		t.Fatal("terminal input accepted while uncertain")
	}
}

func TestWorkerInputReferenceRefreshHonorsCancellationAndDoesNotAdvanceDigest(t *testing.T) {
	b := referenceTestBinding()
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: &serialSpyExecutor{}, InputReference: func(ctx context.Context, _ state.Binding) (string, string, error) {
		<-ctx.Done()
		return "", "", ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if got := w.prepareInputReference(ctx, b, 1); got != "" {
		t.Fatalf("cancelled input got reference: %q", got)
	}
	if w.referenceSentDigest != "" || w.referenceSentEpoch != 0 {
		t.Fatal("cancelled refresh advanced dedupe")
	}
}

func TestWorkerInputReferenceFirstOfflineTurnGetsExplicitUnverifiedStatus(t *testing.T) {
	b := referenceTestBinding()
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: &serialSpyExecutor{}, InputReference: func(context.Context, state.Binding) (string, string, error) { return "", "", errors.New("offline") }})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.prepareInputReference(context.Background(), b, 1); !strings.Contains(got, "本次云端资料暂不可核验") {
		t.Fatalf("offline status silent: %q", got)
	}
}

func TestWorkerInputReferenceOfflinePreservesVerifiedDeletionSnapshot(t *testing.T) {
	b := referenceTestBinding()
	text, digest := "旧学习结论", "snapshot-1"
	var refreshErr error
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: &serialSpyExecutor{}, InputReference: func(context.Context, state.Binding) (string, string, error) { return text, digest, refreshErr }})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.prepareInputReference(context.Background(), b, 1)
	// 云端请求失败时，已完整落盘的本机快照仍能明确用户已删除的当前记录。
	text, digest, refreshErr = "当前学习记录：空；当前项目记忆：空", "snapshot-2", errors.New("offline")
	got := w.prepareInputReference(context.Background(), b, 1)
	if !strings.Contains(got, "本次云端资料暂不可核验") || !strings.Contains(got, "当前学习记录：空") || strings.Contains(got, "旧学习结论") {
		t.Fatalf("verified deletion replaced by old cache: %q", got)
	}
}

type referenceAcceptingExecutor struct{ contents []string }

func (e *referenceAcceptingExecutor) Execute(_ context.Context, req ExecRequest) (ExecResult, error) {
	e.contents = append(e.contents, req.Content)
	if len(e.contents) == 1 {
		return ExecResult{Status: protocol.InputFailed, Message: "failed before accepting input"}, nil
	}
	return ExecResult{Status: protocol.InputCompleted}, nil
}
func (e *referenceAcceptingExecutor) Stop(context.Context) error { return nil }

func TestWorkerInputReferenceFailedExecutorRetainsReferenceForNextRealInput(t *testing.T) {
	b := referenceTestBinding()
	exec := &referenceAcceptingExecutor{}
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: exec, InputReference: func(context.Context, state.Binding) (string, string, error) {
		return "当前学习参考", "snapshot-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		original := fmt.Sprintf("真实新输入%d", n)
		task := claimedTask{input: protocol.InputView{RequestID: fmt.Sprintf("req_accept_%06d", n), Content: original, Source: protocol.SourceMobile, Sequence: uint64(n)}, epoch: 1, lease: "test-lease"}
		w.executeClaimedTask(context.Background(), task)
		got := exec.contents[n-1]
		if strings.Count(got, original) != 1 || !strings.HasSuffix(got, original) {
			t.Fatalf("replayed or changed task: %q", got)
		}
		if n <= 2 && !strings.Contains(got, "当前学习参考") {
			t.Fatalf("unaccepted reference skipped on turn %d: %q", n, got)
		}
		if n == 3 && got != original {
			t.Fatalf("completed reference not deduped: %q", got)
		}
	}
	if len(exec.contents) != 3 {
		t.Fatal("failed task replayed")
	}
}

type independentLocalReferenceError struct{}

func (independentLocalReferenceError) Error() string { return "cloud offline; local verified" }
func (independentLocalReferenceError) ReferenceStatusPrefix() string {
	return "【仅云端未核验】本机已核对历史独立可用。\n\n"
}
func TestWorkerInputReferenceIndependentLocalStatusPreservesEpochDedupeAndUnknownBlock(t *testing.T) {
	b := referenceTestBinding()
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: &serialSpyExecutor{}, InputReference: func(context.Context, state.Binding) (string, string, error) {
		return "【本机已核对历史】公考接续", "local-cloud-composite", independentLocalReferenceError{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	first := w.prepareInputReference(context.Background(), b, 1)
	if !strings.Contains(first, "仅云端未核验") || !strings.Contains(first, "公考接续") || strings.Contains(first, "以下仅为上次完整同步") {
		t.Fatalf("local memory mislabeled: %q", first)
	}
	if got := w.prepareInputReference(context.Background(), b, 1); got != "" {
		t.Fatalf("same composite repeated: %q", got)
	}
	w.mu.Lock()
	w.binding.SwitchEpoch = 2
	b = w.binding
	w.mu.Unlock()
	if got := w.prepareInputReference(context.Background(), b, 2); !strings.Contains(got, "公考接续") {
		t.Fatalf("new epoch lost local context: %q", got)
	}
	w.markUncertainBlocked()
	if got := w.prepareInputReference(context.Background(), b, 2); got != "" {
		t.Fatal("unknown block bypassed by local memory")
	}
}

type referencePrefixError string

func (e referencePrefixError) Error() string                 { return "reference verification failed" }
func (e referencePrefixError) ReferenceStatusPrefix() string { return string(e) }
func TestWorkerInputReferenceDifferentSourceVerificationStatesReinjectNotice(t *testing.T) {
	b := referenceTestBinding()
	status := referencePrefixError("【本机未核验；云端已核验】")
	w, err := New(Config{Binding: b, Client: &serialCheckClient{}, Executor: &serialSpyExecutor{}, InputReference: func(context.Context, state.Binding) (string, string, error) {
		return "相同参考内容", "same-content-digest", status
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.prepareInputReference(context.Background(), b, 1)
	status = "【本机未核验；云端未核验】"
	if got := w.prepareInputReference(context.Background(), b, 1); !strings.Contains(got, "云端未核验") {
		t.Fatalf("changed verification notice deduped away: %q", got)
	}
	if got := w.prepareInputReference(context.Background(), b, 1); got != "" {
		t.Fatalf("same verification notice repeated: %q", got)
	}
}
