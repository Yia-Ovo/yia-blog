package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"yia-link/internal/client"
	"yia-link/internal/cloudchat"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

func TestRunChatModelUsesCloudWithoutRunningDaemon(t *testing.T) {
	t.Setenv("YIA_LINK_STUDY", "")
	var opened protocol.CloudChatOpenReq
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/blog/v1/device/ai/chat/open" || r.Header.Get("Authorization") != "Bearer synthetic-main-device" {
			t.Error("wrong cloud endpoint or authentication")
		}
		_ = json.NewDecoder(r.Body).Decode(&opened)
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudChatView]{Code: 200, Data: protocol.CloudChatView{Conversation: protocol.CloudConversation{ID: "cloud_conversation_0001", ModelKey: "sol", ContextMode: "project"}}})
	}))
	defer server.Close()
	var output, diagnostic bytes.Buffer
	code := run([]string{"chat", "--server", server.URL, "--token", "synthetic-main-device", "--state-dir", t.TempDir(), "--link-id", "link_0123456789abcdef", "--model", "sol", "--status"}, strings.NewReader(""), &output, &diagnostic)
	if code != 0 || opened.ModelKey != "sol" || opened.ContextMode != "project" || !strings.Contains(output.String(), "cloud_conversation_0001") {
		t.Fatalf("cloud routing failed: code=%d request=%+v out=%s err=%s", code, opened, output.String(), diagnostic.String())
	}
}

func TestRunChatStudyEnvironmentSelectsCloudAndLocalOverridesIt(t *testing.T) {
	t.Setenv("YIA_LINK_STUDY", "training")
	dir := t.TempDir()
	store, err := state.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(func(value *state.LocalState) error {
		value.Bindings["link_0123456789abcdef"] = state.Binding{LinkID: "link_0123456789abcdef", ProjectID: "project", Enabled: true}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var opened protocol.CloudChatOpenReq
		_ = json.NewDecoder(r.Body).Decode(&opened)
		if opened.StudyID != "training" {
			t.Error("lost explicit study topic")
		}
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudChatView]{Code: 200, Data: protocol.CloudChatView{Conversation: protocol.CloudConversation{ID: "cloud_conversation_0001", ModelKey: "sol", ContextMode: "project"}}})
	}))
	defer server.Close()
	base := []string{"chat", "--server", server.URL, "--token", "synthetic-main-device", "--state-dir", dir, "--status"}
	var output, diagnostic bytes.Buffer
	if code := run(base, strings.NewReader(""), &output, &diagnostic); code != 0 || calls != 1 {
		t.Fatalf("study did not use cloud: %d %s", code, diagnostic.String())
	}
	output.Reset()
	diagnostic.Reset()
	if code := run(append(base, "--local"), strings.NewReader(""), &output, &diagnostic); code == 0 || calls != 1 || !strings.Contains(diagnostic.String(), "共享后台") {
		t.Fatalf("local mode used cloud: %d %s", code, diagnostic.String())
	}
}

func TestRunChatRejectsMixedLocalAndCloudModel(t *testing.T) {
	var output, diagnostic bytes.Buffer
	code := run([]string{"chat", "--local", "--model", "sol"}, strings.NewReader(""), &output, &diagnostic)
	if code != 2 {
		t.Fatalf("mixed route accepted: %d %s", code, diagnostic.String())
	}
}

func TestCloudChatHelpDoesNotRevealEnvironmentCredential(t *testing.T) {
	t.Setenv("YIA_LINK_TOKEN", "synthetic-secret-not-for-help")
	var output, diagnostic bytes.Buffer
	_ = run([]string{"chat", "--help"}, strings.NewReader(""), &output, &diagnostic)
	if strings.Contains(output.String()+diagnostic.String(), "synthetic-secret-not-for-help") {
		t.Fatal("help revealed the environment credential")
	}
}

func TestRunChatDoesNotSendWithUnconfirmedModelSelection(t *testing.T) {
	t.Setenv("YIA_LINK_STUDY", "training")
	conversation := protocol.CloudConversation{ID: "cloud_conversation_0001", ContextMode: "project", StudyID: "project:training", ModelKey: "sol"}
	sends := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/blog/v1/device/ai/chat/open":
			_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudChatView]{Code: 200, Data: protocol.CloudChatView{Conversation: conversation}})
		case "/api/blog/v1/device/ai/chat/conversation":
			_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudConversation]{Code: 200, Data: conversation})
		case "/api/blog/v1/device/ai/chat/send":
			sends++
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{Code: 500})
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	api, _ := client.NewHTTPClient(server.URL, "synthetic-main-device", nil)
	session, err := cloudchat.New(api, cloudchat.Options{StateDir: dir, LinkID: "link_0123456789abcdef", StudyID: "training", ModelKey: "sol"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Send(t.Context(), "原提问"); err == nil {
		t.Fatal("expected lost receipt")
	}
	var output, diagnostic bytes.Buffer
	code := run([]string{"chat", "--server", server.URL, "--token", "synthetic-main-device", "--state-dir", dir, "--link-id", "link_0123456789abcdef", "--model", "cc", "--send", "不应发送的新提问"}, strings.NewReader(""), &output, &diagnostic)
	if code != 1 || sends != 1 || !strings.Contains(diagnostic.String(), "暂未切换模型") {
		t.Fatalf("new question used an unconfirmed model: %d sends=%d err=%s", code, sends, diagnostic.String())
	}
}

func TestDiscoverCloudLinkPrefersCurrentWorkspaceAndAllowsOfflineBinding(t *testing.T) {
	store, err := state.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	_, err = store.Update(func(value *state.LocalState) error {
		value.Bindings["link_0123456789abcdef"] = state.Binding{LinkID: "link_0123456789abcdef", ProjectID: "project", LocalRoot: cwd, Enabled: false, UpdatedAt: time.Now().Add(-time.Hour)}
		value.Bindings["other_0123456789abcdef"] = state.Binding{LinkID: "other_0123456789abcdef", ProjectID: "project", LocalRoot: t.TempDir(), Enabled: true, UpdatedAt: time.Now()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	link, err := discoverCloudLink(store, "", "project")
	if err != nil || link != "link_0123456789abcdef" {
		t.Fatalf("picked wrong project: %s %v", link, err)
	}
}
