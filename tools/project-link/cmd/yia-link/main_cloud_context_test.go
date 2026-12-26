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
	"yia-link/internal/cloudsync"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/terminal"
)

func TestAttachActivelySyncsWithoutSessionStartAndKeepsConnectionOnFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "offline"}[fail], func(t *testing.T) {
			stateDir, ws := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(ws, ".private"), 0700); err != nil {
				t.Fatal(err)
			}
			binding := state.Binding{LinkID: "lnk_attachcloud00001", InstanceID: "inst_attachcloud001", ProjectID: "yia-blog", LocalRoot: ws, Enabled: true, SwitchEpoch: 1, Engine: protocol.EngineCC}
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
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != "Bearer synthetic-token" {
					t.Error("missing token")
				}
				if fail {
					http.Error(w, "offline", 503)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": cloudsync.SyncResp{MetadataComplete: true, ProjectMemory: "手机保存的最新记忆", LearningRecords: []cloudsync.SyncLearningRecord{{ID: "learning", Question: "当前问题", Correction: "最新订正"}}}})
			}))
			defer srv.Close()
			var errBuf bytes.Buffer
			code := runChat(context.Background(), []string{"--state-dir", stateDir, "--link-id", binding.LinkID, "--server", srv.URL, "--token", "synthetic-token"}, strings.NewReader("/exit\n"), io.Discard, &errBuf)
			if code != 0 || calls.Load() != 1 {
				t.Fatalf("attach code=%d sync calls=%d stderr=%s", code, calls.Load(), errBuf.String())
			}
			if fail {
				if !strings.Contains(errBuf.String(), "同步未完成") || !strings.Contains(errBuf.String(), "继续连接") {
					t.Fatalf("silent failure: %s", errBuf.String())
				}
				return
			}
			reference, err := cloudsync.ReadInputReference(ws)
			if err != nil || !strings.Contains(reference.Text, "最新订正") || !strings.Contains(reference.Text, "手机保存的最新记忆") {
				t.Fatalf("attach did not sync metadata: %+v %v", reference, err)
			}
		})
	}
}

func TestLocalReferenceRefreshIsBoundedAndRetainsCachedSnapshot(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".private"), 0700); err != nil {
		t.Fatal(err)
	}
	var offline atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": cloudsync.SyncResp{MetadataComplete: true, ProjectMemory: "上次完整同步记忆"}})
	}))
	defer srv.Close()
	cf := commonFlags{server: srv.URL, token: "synthetic-token"}
	binding := state.Binding{LocalRoot: ws}
	fn := daemonInputReference(cf)
	first, digest, err := fn(context.Background(), binding)
	if err != nil || !strings.Contains(first, "上次完整同步记忆") {
		t.Fatalf("initial sync failed: %s %v", first, err)
	}
	cursorPath := filepath.Join(ws, filepath.FromSlash(cloudsync.SyncDirRel), cloudsync.CursorFileName)
	before, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	offline.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	started := time.Now()
	cached, cachedDigest, err := fn(ctx, binding)
	if err == nil || time.Since(started) > time.Second || cached != first || cachedDigest != digest {
		t.Fatalf("bounded refresh lost cached snapshot: %q %v", cached, err)
	}
	after, err := os.ReadFile(cursorPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed request advanced sync cursor")
	}
}
