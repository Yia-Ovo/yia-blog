package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yia-link/internal/protocol"
)

func TestStudyClientUsesIndependentMemoryEndpointsAndCredentials(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-study-device" {
			t.Error("device credential missing")
		}
		paths = append(paths, r.URL.Path)
		if r.URL.Path == studyBasePath+"/turn" {
			var request map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if string(request["expected_revision"]) != "0" {
				t.Error("explicit initial revision missing")
			}
		}
		if r.Method == http.MethodGet && r.URL.Query().Get("study_id") != protocol.DefaultStudyTopic {
			t.Error("study identity missing")
		}
		_ = json.NewEncoder(w).Encode(protocol.Envelope[protocol.StudySnapshot]{Code: protocol.CodeOK, Data: protocol.StudySnapshot{Revision: 1, StudyID: "yia-blog:" + protocol.DefaultStudyTopic}})
	}))
	defer server.Close()
	c, err := NewHTTPClient(server.URL, "synthetic-study-device", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Study(context.Background(), "lnk_0123456789abcdef", protocol.DefaultStudyTopic); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveStudy(context.Background(), protocol.SaveStudyReq{StudyID: protocol.DefaultStudyTopic}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveStudyTurn(context.Background(), protocol.SaveStudyTurnReq{StudyID: protocol.DefaultStudyTopic}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(paths, ",") != studyBasePath+","+studyBasePath+"/save,"+studyBasePath+"/turn" {
		t.Fatalf("wrong routes: %v", paths)
	}
}

func TestStudyClientReportsConflictWithoutLeakingCredential(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{Code: 409, Msg: "conflict synthetic-study-device"})
	}))
	defer server.Close()
	c, err := NewHTTPClient(server.URL, "synthetic-study-device", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.SaveStudy(context.Background(), protocol.SaveStudyReq{})
	if err == nil || strings.Contains(err.Error(), "synthetic-study-device") || !strings.Contains(err.Error(), "409") {
		t.Fatalf("unsafe conflict: %v", err)
	}
}
