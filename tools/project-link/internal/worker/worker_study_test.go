package worker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/studymemory"
)

type studyFlowExecutor struct {
	requests  []ExecRequest
	result    ExecResult
	err       error
	onExecute func(ExecRequest)
}

func (e *studyFlowExecutor) Execute(_ context.Context, req ExecRequest) (ExecResult, error) {
	e.requests = append(e.requests, req)
	if e.onExecute != nil {
		e.onExecute(req)
	}
	return e.result, e.err
}
func (*studyFlowExecutor) Stop(context.Context) error { return nil }

func studyWorker(t *testing.T, cfg Config) (*Worker, *serialCheckClient) {
	t.Helper()
	b := referenceTestBinding()
	b.Engine = protocol.EngineSol
	cli := &serialCheckClient{}
	cfg.Binding, cfg.Client = b, cli
	w, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.pendingHandoffPrefix, w.pendingHandoffEpoch = "旧接力资料", 1
	return w, cli
}

func studyTask(id string) claimedTask {
	return claimedTask{input: protocol.InputView{RequestID: id, Content: "本轮真实训练问题", Sequence: 1, Source: protocol.SourceMobile}, epoch: 1, lease: "study_test_lease"}
}

func studyFinalReport(t *testing.T, cli *serialCheckClient, id string) protocol.ReportReq {
	t.Helper()
	cli.mu.Lock()
	defer cli.mu.Unlock()
	for i := len(cli.reportReqs) - 1; i >= 0; i-- {
		if cli.reportReqs[i].RequestID == id && cli.reportReqs[i].Phase != protocol.InputRunning {
			return cli.reportReqs[i]
		}
	}
	t.Fatal("final study report missing")
	return protocol.ReportReq{}
}

func TestWorkerStudyPreparePrecedesModelAndAuthorityIsLast(t *testing.T) {
	order := []string{}
	exec := &studyFlowExecutor{result: ExecResult{Status: protocol.InputCompleted, Answer: "真实完成回答"}}
	var w *Worker
	var cli *serialCheckClient
	w, cli = studyWorker(t, Config{Executor: exec,
		StudyPrepare: func(_ context.Context, _ state.Binding, input protocol.InputView) (string, error) {
			_, _, _ = w.Snapshot()
			order = append(order, "prepare")
			if input.Content != "本轮真实训练问题" {
				t.Fatal("prepare input changed")
			}
			return "本轮权威训练版本7", nil
		},
		InputReference: func(context.Context, state.Binding) (string, string, error) {
			order = append(order, "reference")
			return "其他历史参考", "digest", nil
		},
		StudyTurn: func(_ context.Context, _ state.Binding, input protocol.InputView, answer string) error {
			order = append(order, "turn")
			if input.Content != "本轮真实训练问题" || answer != "真实完成回答" {
				t.Fatal("recorded turn changed")
			}
			return nil
		},
	})
	exec.onExecute = func(ExecRequest) { order = append(order, "model") }
	task := studyTask("req_worker_study_0001")
	w.executeClaimedTask(context.Background(), task)
	if strings.Join(order, ",") != "prepare,reference,model,turn" || len(exec.requests) != 1 {
		t.Fatal("prepare/model order or execution count:", order)
	}
	content := exec.requests[0].Content
	if strings.Index(content, "本轮权威训练版本7") < strings.Index(content, "旧接力资料") || strings.Index(content, "本轮权威训练版本7") < strings.Index(content, "其他历史参考") || !strings.HasSuffix(content, task.input.Content) || strings.Count(content, task.input.Content) != 1 {
		t.Fatal("authority ordering or original input changed:", content)
	}
	if w.pendingHandoffPrefix != "" || w.pendingHandoffEpoch != 0 {
		t.Fatal("real model did not consume one-time handoff")
	}
	if report := studyFinalReport(t, cli, task.input.RequestID); report.Phase != protocol.InputCompleted || report.Answer != "真实完成回答" {
		t.Fatal("completed answer changed:", report)
	}
}

func TestWorkerStudyPrepareFailureDoesNotStartModelOrConsumeHandoff(t *testing.T) {
	exec := &studyFlowExecutor{result: ExecResult{Status: protocol.InputCompleted, Answer: "成功新回答"}}
	fail := true
	abortCalls, referenceCalls := 0, 0
	w, cli := studyWorker(t, Config{Executor: exec,
		StudyPrepare: func(context.Context, state.Binding, protocol.InputView) (string, error) {
			if fail {
				return "", errors.New("server version unavailable")
			}
			return "已固定训练版本", nil
		},
		InputReference: func(context.Context, state.Binding) (string, string, error) { referenceCalls++; return "", "", nil },
		StudyAbort:     func(context.Context, state.Binding, protocol.InputView) error { abortCalls++; return nil },
	})
	first := studyTask("req_worker_study_0002")
	w.executeClaimedTask(context.Background(), first)
	if len(exec.requests) != 0 || referenceCalls != 0 || abortCalls != 1 || w.pendingHandoffPrefix != "旧接力资料" || w.pendingHandoffEpoch != 1 {
		t.Fatal("failed preparation consumed work or handoff")
	}
	if report := studyFinalReport(t, cli, first.input.RequestID); report.Phase != protocol.InputFailed || !strings.Contains(report.Message, "模型未启动") {
		t.Fatal("pre-model failure became unknown:", report)
	}
	if _, _, blocked := w.Snapshot(); blocked {
		t.Fatal("known preparation failure blocked unrelated next request")
	}
	fail = false
	second := studyTask("req_worker_study_0003")
	w.executeClaimedTask(context.Background(), second)
	if len(exec.requests) != 1 || !strings.Contains(exec.requests[0].Content, "旧接力资料") || w.pendingHandoffPrefix != "" {
		t.Fatal("next real input did not consume retained handoff exactly once")
	}
}

func TestWorkerStudyMemoryCommandDoesNotPrepareModelOrConsumeHandoff(t *testing.T) {
	exec := &studyFlowExecutor{}
	calls := 0
	w, cli := studyWorker(t, Config{Executor: exec,
		MemoryCommand: func(context.Context, state.Binding, protocol.InputView) (ExecResult, bool, error) {
			return ExecResult{Status: protocol.InputCompleted, Answer: "云端已持久保存"}, true, nil
		},
		StudyPrepare: func(context.Context, state.Binding, protocol.InputView) (string, error) { calls++; return "", nil },
		StudyTurn:    func(context.Context, state.Binding, protocol.InputView, string) error { calls++; return nil },
		StudyAbort:   func(context.Context, state.Binding, protocol.InputView) error { calls++; return nil },
	})
	task := studyTask("req_worker_study_0004")
	task.input.Content = " 长期记忆化 "
	w.executeClaimedTask(context.Background(), task)
	if calls != 0 || len(exec.requests) != 0 || w.pendingHandoffPrefix != "旧接力资料" || w.pendingHandoffEpoch != 1 {
		t.Fatal("standalone command consumed model or handoff")
	}
	if report := studyFinalReport(t, cli, task.input.RequestID); report.Phase != protocol.InputCompleted || report.Answer != "云端已持久保存" {
		t.Fatal("durable command receipt missing:", report)
	}
}

func TestWorkerStudyPersistedReminderKeepsAnswerAndDoesNotClaimPending(t *testing.T) {
	for _, sample := range []struct {
		name    string
		err     error
		pending bool
	}{
		{"archive_only", &studymemory.ArchiveOnlyError{}, false},
		{"persisted_cache_failure", &studymemory.PersistedError{Err: errors.New("cache failed")}, false},
		{"network_pending", errors.New("network unavailable"), true},
	} {
		t.Run(sample.name, func(t *testing.T) {
			exec := &studyFlowExecutor{result: ExecResult{Status: protocol.InputCompleted, Answer: "保留原模型回答"}}
			aborts := 0
			w, cli := studyWorker(t, Config{Executor: exec, StudyTurn: func(context.Context, state.Binding, protocol.InputView, string) error { return sample.err }, StudyAbort: func(context.Context, state.Binding, protocol.InputView) error { aborts++; return nil }})
			task := studyTask("req_worker_study_0005")
			w.executeClaimedTask(context.Background(), task)
			report := studyFinalReport(t, cli, task.input.RequestID)
			if report.Phase != protocol.InputCompleted || report.Answer != "保留原模型回答" || len(exec.requests) != 1 || aborts != 0 {
				t.Fatal("study reminder changed answer or executed model again:", report)
			}
			if strings.Contains(report.Message, "补传") != sample.pending {
				t.Fatal("persisted result was mislabeled pending:", report.Message)
			}
		})
	}
}

func TestWorkerStudyAbortOnlyDiscardsKnownEmptyTerminalResults(t *testing.T) {
	for _, sample := range []struct {
		name, status, answer string
		err                  error
		discard              bool
	}{
		{"failed", protocol.InputFailed, "", nil, true},
		{"cancelled", protocol.InputCancelled, "", nil, true},
		{"uncertain", protocol.InputUncertain, "", nil, false},
		{"interrupted", protocol.InputFailed, "", errors.New("unknown execution"), false},
		{"partial_answer", protocol.InputFailed, "需要核对的部分回答", nil, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			exec := &studyFlowExecutor{result: ExecResult{Status: sample.status, Answer: sample.answer}, err: sample.err}
			calls := 0
			w, _ := studyWorker(t, Config{Executor: exec, StudyAbort: func(context.Context, state.Binding, protocol.InputView) error { calls++; return nil }})
			w.executeClaimedTask(context.Background(), studyTask("req_worker_study_0006"))
			if (calls == 1) != sample.discard || calls > 1 {
				t.Fatalf("wrong prepared cleanup for %s: %d", sample.name, calls)
			}
		})
	}
}

func TestWorkerStudyBindingChangeBeforeModelPreservesHandoff(t *testing.T) {
	exec := &studyFlowExecutor{result: ExecResult{Status: protocol.InputCompleted}}
	var w *Worker
	var cli *serialCheckClient
	w, cli = studyWorker(t, Config{Executor: exec, StudyPrepare: func(context.Context, state.Binding, protocol.InputView) (string, error) {
		w.mu.Lock()
		w.binding.SwitchEpoch = 2
		w.mu.Unlock()
		return "prepared old binding", nil
	}})
	task := studyTask("req_worker_study_0007")
	w.executeClaimedTask(context.Background(), task)
	if len(exec.requests) != 0 || w.pendingHandoffPrefix != "旧接力资料" {
		t.Fatal("changed binding executed or consumed handoff")
	}
	if report := studyFinalReport(t, cli, task.input.RequestID); report.Phase != protocol.InputFailed {
		t.Fatal("known changed binding was not failed")
	}
}
