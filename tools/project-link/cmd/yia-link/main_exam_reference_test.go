package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"yia-link/internal/client"
	"yia-link/internal/cloudsync"
	"yia-link/internal/localmemory"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/terminal"
	"yia-link/internal/worker"
)

func localExamBindingFixture(t *testing.T) (state.Binding, string, string) {
	t.Helper()
	root := t.TempDir()
	binding := state.Binding{LinkID: "lnk_examcontinuation01", InstanceID: "inst_examcontinue001", ProjectID: "yia-blog", LocalRoot: root, Enabled: true, Engine: protocol.EngineSol, NativeSessionID: "sol-test-thread", SwitchEpoch: 1, WriterState: protocol.WriterIdle}
	memory := "已完成第164题，待答165–167；只接续此测试进度。"
	path := filepath.Join(root, filepath.FromSlash(localmemory.ExamMemoryRelativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(localmemory.ExamMemory{Version: 1, LinkID: binding.LinkID, SourceNativeSessionID: "03fab8d5-b43b-45e6-8368-3c7c9c75d874", TargetModel: "gpt-6.1-sol", Memory: memory})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return binding, path, memory
}

func TestExamReferenceCloudFailurePreservesIndependentLocalMemoryAndDeletion(t *testing.T) {
	binding, path, memory := localExamBindingFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "synthetic offline", 503) }))
	defer srv.Close()
	cf := commonFlags{server: srv.URL, token: "synthetic-token"}
	first, hasLocal, err := combinedInputReference(context.Background(), cf, binding)
	status, ok := err.(*referenceStatusError)
	if !hasLocal || !ok || status.cloudErr == nil || status.localErr != nil || !strings.Contains(first.Text, "本机已核对历史") || !strings.Contains(first.Text, memory) || !strings.Contains(status.ReferenceStatusPrefix(), "经过独立本机核验") {
		t.Fatalf("local history treated as failed cloud snapshot: %+v %v", first, err)
	}
	if strings.Contains(first.Text, "云端当前学习记录") {
		t.Fatal("local memory forged cloud completeness")
	}
	same, _, _ := combinedInputReference(context.Background(), cf, binding)
	if same.Digest != first.Digest {
		t.Fatal("unchanged local memory changed dedupe")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	deleted, hasLocal, err := combinedInputReference(context.Background(), cf, binding)
	if hasLocal || err == nil || deleted.Digest == first.Digest || strings.Contains(deleted.Text, memory) || !strings.Contains(deleted.Text, "没有已核对") {
		t.Fatalf("deleted memory resurrected on cloud failure: %+v %v", deleted, err)
	}
}

func TestExamReferenceLocalCorruptionDoesNotInvalidateVerifiedCloudSnapshot(t *testing.T) {
	binding, path, memory := localExamBindingFixture(t)
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": cloudsync.SyncResp{MetadataComplete: true, ProjectMemory: "已核验云端项目记忆"}})
	}))
	defer srv.Close()
	reference, hasLocal, err := combinedInputReference(context.Background(), commonFlags{server: srv.URL, token: "synthetic-token"}, binding)
	status, ok := err.(*referenceStatusError)
	if hasLocal || !ok || status.cloudErr != nil || status.localErr == nil || !strings.Contains(reference.Text, "已核验云端项目记忆") || strings.Contains(reference.Text, memory) || strings.Contains(status.ReferenceStatusPrefix(), "本次云端资料暂不可核验") {
		t.Fatalf("independent reference status lost: %+v %v", reference, err)
	}
}

func TestAttachExamMemoryWorksWithoutCloudCredentials(t *testing.T) {
	binding, _, _ := localExamBindingFixture(t)
	stateDir := t.TempDir()
	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(st *state.LocalState) error { st.Bindings[binding.LinkID] = binding; return nil }); err != nil {
		t.Fatal(err)
	}
	hub, err := terminal.NewHub(terminal.HubConfig{StateDir: stateDir, Binding: binding})
	if err != nil {
		t.Fatal(err)
	}
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	t.Setenv("YIA_LINK_SERVER", "")
	t.Setenv("YIA_LINK_TOKEN", "")
	var stderr bytes.Buffer
	code := runChat(context.Background(), []string{"--state-dir", stateDir, "--link-id", binding.LinkID}, strings.NewReader("/exit\n"), io.Discard, &stderr)
	if code != 0 || !strings.Contains(stderr.String(), "本机已核对的公考长期记忆可用") || !strings.Contains(stderr.String(), "同步未完成") {
		t.Fatalf("attach cannot use local history honestly: code=%d %s", code, stderr.String())
	}
}

type examReferenceExecutor struct{ received chan worker.ExecRequest }

func (e *examReferenceExecutor) Execute(_ context.Context, req worker.ExecRequest) (worker.ExecResult, error) {
	e.received <- req
	return worker.ExecResult{Status: protocol.InputCompleted}, nil
}
func (e *examReferenceExecutor) Stop(context.Context) error { return nil }

func TestExamReferenceNextRealInputUsesLocalHistoryWithoutReplay(t *testing.T) {
	binding, _, memory := localExamBindingFixture(t)
	original := "继续165–167"
	transcript := filepath.Join(binding.LocalRoot, "native-history.jsonl")
	sentinel := []byte("synthetic historical transcript\n")
	if err := os.WriteFile(transcript, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	var claimed atomic.Bool
	var executions atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		envelope := func(data any) {
			_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{Code: protocol.CodeOK, Data: data})
		}
		switch r.URL.Path {
		case "/api/blog/v1/device/ai/cloud-sync":
			http.Error(w, "synthetic offline", 503)
		case "/api/blog/v1/device/ai/link/heartbeat":
			envelope(protocol.LinkView{LinkID: binding.LinkID, InstanceID: binding.InstanceID, ProjectID: binding.ProjectID, Enabled: true, Engine: protocol.EngineSol, NativeSessionID: binding.NativeSessionID, SwitchEpoch: 1, WriterState: protocol.WriterIdle})
		case "/api/blog/v1/device/ai/link/claim":
			if claimed.Swap(true) {
				envelope(protocol.ClaimResp{})
				return
			}
			envelope(protocol.ClaimResp{Lease: "test-lease", Input: &protocol.InputView{LinkID: binding.LinkID, RequestID: "req_examcontinue0001", SwitchEpoch: 1, Sequence: 1, Source: protocol.SourceMobile, Content: original}})
		case "/api/blog/v1/device/ai/link/report":
			var req protocol.ReportReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Phase == protocol.InputCompleted {
				executions.Add(1)
			}
			envelope(protocol.ReportResp{Input: protocol.InputView{LinkID: binding.LinkID, RequestID: req.RequestID, SwitchEpoch: 1, Status: req.Phase}})
		default:
			http.Error(w, "unexpected fake endpoint", 404)
		}
	}))
	defer srv.Close()
	dev, err := client.NewHTTPClient(srv.URL, "synthetic-token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	executor := &examReferenceExecutor{received: make(chan worker.ExecRequest, 2)}
	instance, err := worker.New(worker.Config{Binding: binding, Client: dev, Executor: executor, InputReference: daemonInputReference(commonFlags{server: srv.URL, token: "synthetic-token"}), PollInterval: 10 * time.Millisecond, HeartbeatInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- instance.Run(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case req := <-executor.received:
		if req.Engine != protocol.EngineSol || req.NativeSessionID != binding.NativeSessionID || !strings.Contains(req.Content, "本次云端资料暂不可核验") || !strings.Contains(req.Content, "本机已核对历史") || !strings.Contains(req.Content, memory) || strings.Count(req.Content, original) != 1 || !strings.HasSuffix(req.Content, original) {
			t.Fatalf("wrong continuation or identity: %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("real new input not executed")
	}
	deadline := time.Now().Add(time.Second)
	for executions.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if executions.Load() != 1 {
		t.Fatalf("unexpected task completion count: %d", executions.Load())
	}
	current, err := os.ReadFile(transcript)
	if err != nil || !bytes.Equal(current, sentinel) {
		t.Fatal("native history changed")
	}
}
