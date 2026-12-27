package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yia-link/internal/protocol"
)

func TestCloudChatClientUsesDeviceCredentialAndIndependentEndpoints(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-cloud-device" {
			t.Error("missing device authentication")
		}
		paths = append(paths, r.URL.Path)
		conversation := protocol.CloudConversation{ID: "cloud_conversation_0001", ModelKey: "sol"}
		if r.URL.Path == cloudChatBasePath+"/open" {
			var request protocol.CloudChatOpenReq
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ModelKey != "sol" || request.StudyID != "training" {
				t.Errorf("wrong open request: %+v %v", request, err)
			}
			_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudChatView]{Code: protocol.CodeOK, Data: protocol.CloudChatView{Conversation: conversation}})
			return
		}
		if r.Method == http.MethodGet && (r.URL.Query().Get("id") != conversation.ID || r.URL.Query().Get("origin_link_id") != "link_0123456789abcdef") {
			t.Error("missing conversation scope")
		}
		if r.URL.Path == cloudChatBasePath+"/send" {
			var request protocol.CloudChatSendReq
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.RequestID != "request_0123456789abcdef" || request.Content != "完整原提问" {
				t.Errorf("wrong send request: %+v %v", request, err)
			}
		}
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.CloudConversation]{Code: protocol.CodeOK, Data: conversation})
	}))
	defer server.Close()
	api, err := NewHTTPClient(server.URL, "synthetic-cloud-device", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := api.OpenCloudChat(ctx, protocol.CloudChatOpenReq{ModelKey: "sol", StudyID: "training"}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SelectCloudModel(ctx, protocol.CloudChatModelReq{ModelKey: "sol"}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SendCloudMessage(ctx, protocol.CloudChatSendReq{RequestID: "request_0123456789abcdef", Content: "完整原提问"}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CloudConversation(ctx, "link_0123456789abcdef", "cloud_conversation_0001"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(paths, ",") != cloudChatBasePath+"/open,"+cloudChatBasePath+"/model,"+cloudChatBasePath+"/send,"+cloudChatBasePath+"/conversation" {
		t.Fatalf("wrong routes: %v", paths)
	}
}

func TestCloudChatStreamParsesSnapshotAndEventsWithoutShortRequestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != cloudChatBasePath+"/events" || r.URL.Query().Get("id") != "cloud_conversation_0001" || r.Header.Get("Authorization") != "Bearer synthetic-cloud-device" {
			t.Error("wrong stream scope")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: snapshot\ndata: {\"conversation_id\":\"cloud_conversation_0001\",\"request_id\":\"stream_request_0001\",\"model_key\":\"sol\",\"content\":\"已有原文\",\"active\":true}\n\n")
		for _, kind := range []string{"delta", "status", "done"} {
			_, _ = io.WriteString(w, "event: "+kind+"\ndata: {\"type\":\""+kind+"\",\n")
			_, _ = io.WriteString(w, "data: \"conversation_id\":\"cloud_conversation_0001\",\"request_id\":\"stream_request_0001\",\"delta\":\"新原文\"}\n\n")
		}
	}))
	defer server.Close()
	api, _ := NewHTTPClient(server.URL, "synthetic-cloud-device", &http.Client{Timeout: time.Nanosecond})
	var updates []protocol.CloudStreamUpdate
	err := api.SubscribeCloudChat(context.Background(), "link_0123456789abcdef", "cloud_conversation_0001", func(update protocol.CloudStreamUpdate) { updates = append(updates, update) })
	if !errors.Is(err, io.EOF) || len(updates) != 4 || updates[0].Snapshot == nil || updates[0].Snapshot.Content != "已有原文" || updates[1].Event.Delta != "新原文" {
		t.Fatalf("invalid stream updates: %+v %v", updates, err)
	}
}

func TestCloudChatStreamCancellationReleasesConnection(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}))
	defer server.Close()
	api, _ := NewHTTPClient(server.URL, "synthetic-cloud-device", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err := api.SubscribeCloudChat(ctx, "link_0123456789abcdef", "cloud_conversation_0001", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stream ignored cancellation: %v", err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("stream connection did not close")
	}
}

func TestCloudChatClientRejectsBusinessFailureAndMasksCredential(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{Code: 429, Msg: "busy synthetic-cloud-device"})
			}))
			defer server.Close()
			api, _ := NewHTTPClient(server.URL, "synthetic-cloud-device", nil)
			_, err := api.OpenCloudChat(context.Background(), protocol.CloudChatOpenReq{})
			if err == nil || !strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "synthetic-cloud-device") {
				t.Fatalf("unsafe rejection: %v", err)
			}
		})
	}
}

func TestCloudChatClientRejectsMissingOrOversizedData(t *testing.T) {
	for _, body := range []string{`{"code":200,"data":null}`, strings.Repeat("x", maxResponseBytes+1)} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		api, _ := NewHTTPClient(server.URL, "synthetic", nil)
		_, err := api.CloudConversation(context.Background(), "link_0123456789abcdef", "cloud_conversation_0001")
		server.Close()
		if err == nil {
			t.Fatal("invalid response was accepted")
		}
	}
}
