package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

func daemonStudyFixture(t *testing.T, mode string) (commonFlags, state.Binding, *atomic.Int32) {
	t.Helper()
	binding := state.Binding{LinkID: "lnk_daemon_study001", ProjectID: "yia-blog", LocalRoot: t.TempDir(), Engine: protocol.EngineSol, NativeSessionID: "native-daemon-study", InstanceID: "inst_daemon_study001", SwitchEpoch: 1, Enabled: true}
	var saves atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		snapshot := protocol.StudySnapshot{OriginLinkID: binding.LinkID, ProjectID: binding.ProjectID, StudyID: "yia-blog:" + protocol.DefaultStudyTopic, Revision: 1, Summary: "已有共同训练摘要", PendingQuestion: "手机下一题", UpdatedAt: time.Now().UTC()}
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/device/ai/study"):
			if mode == "no_seed" {
				snapshot.Revision = 0
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "ok", "data": snapshot})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/device/ai/study/save"):
			saves.Add(1)
			if mode == "transport" {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
				return
			}
			if mode == "conflict" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 409, "msg": "训练状态已有新版本", "data": nil})
				return
			}
			if mode == "cache_failure" {
				if err := filepath.WalkDir(binding.LocalRoot, func(path string, entry os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !entry.IsDir() && entry.Name() == "current.json" {
						return os.WriteFile(path, []byte("invalid-current-cache"), 0600)
					}
					return nil
				}); err != nil {
					t.Error(err)
				}
			}
			snapshot.Revision = 2
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "ok", "data": snapshot})
		default:
			t.Errorf("unexpected endpoint; daemon memory command must not execute models: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return commonFlags{server: server.URL, token: "synthetic-study-device-token", study: protocol.DefaultStudyTopic}, binding, &saves
}

func TestDaemonStudyKeyword409IsKnownFailed(t *testing.T) {
	cf, b, saves := daemonStudyFixture(t, "conflict")
	result, handled, err := daemonMemoryCommand(cf)(context.Background(), b, protocol.InputView{RequestID: "req_daemon_study001", Content: "长期记忆化"})
	if err != nil || !handled || result.Status != protocol.InputFailed || saves.Load() != 1 || strings.Contains(result.Message, "结果待核对") {
		t.Fatalf("explicit API conflict became unknown or executed again: %+v handled=%v saves=%d err=%v", result, handled, saves.Load(), err)
	}
}

func TestDaemonStudyKeywordTransportLossRemainsUnknown(t *testing.T) {
	cf, b, saves := daemonStudyFixture(t, "transport")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, handled, err := daemonMemoryCommand(cf)(ctx, b, protocol.InputView{RequestID: "req_daemon_study002", Content: "长期记忆化"})
	if err == nil || !handled || result.Status != protocol.InputUncertain || saves.Load() < 1 || !strings.Contains(result.Message, "结果待核对") {
		t.Fatalf("transport loss incorrectly claimed failure/success: %+v handled=%v saves=%d err=%v", result, handled, saves.Load(), err)
	}
}

func TestDaemonStudyKeywordWithoutVerifiedSeedFailsBeforeSave(t *testing.T) {
	cf, b, saves := daemonStudyFixture(t, "no_seed")
	result, handled, err := daemonMemoryCommand(cf)(context.Background(), b, protocol.InputView{RequestID: "req_daemon_study003", Content: "长期记忆化"})
	if err != nil || !handled || result.Status != protocol.InputFailed || saves.Load() != 0 {
		t.Fatalf("unverified seed started save/model or became unknown: %+v handled=%v saves=%d err=%v", result, handled, saves.Load(), err)
	}
}

func TestDaemonStudyKeywordCurrentSaveCacheFailureStillConfirmsPersisted(t *testing.T) {
	cf, b, saves := daemonStudyFixture(t, "cache_failure")
	result, handled, err := daemonMemoryCommand(cf)(context.Background(), b, protocol.InputView{RequestID: "req_daemon_study004", Content: "长期记忆化"})
	if err != nil || !handled || result.Status != protocol.InputCompleted || saves.Load() != 1 || !strings.Contains(result.Answer, "云端已保存") {
		t.Fatalf("confirmed current checkpoint was mislabeled unpersisted: %+v handled=%v saves=%d err=%v", result, handled, saves.Load(), err)
	}
}
