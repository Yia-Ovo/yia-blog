package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type attachmentAdmins struct{ repo.AdminMysqlRepo }

func (attachmentAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	return &model.AdminModel{ID: id, Role: consts.AdminRoleNormal, Status: consts.AdminStatusEnabled}, nil
}

func TestAIAttachmentsReachProviderPersistAndRemainPrivate(t *testing.T) {
	var calls atomic.Int32
	requests := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer fixture-key" || payload["store"] != false {
			t.Error("invalid provider contract")
		}
		input, _ := json.Marshal(payload["input"])
		requests <- string(input)
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"fixture answer"}]}]}`))
	}))
	defer server.Close()
	directory := t.TempDir()
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(attachmentAdmins{}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	makeApp := func() *AIAppService {
		return NewAIAppService(domain, infrarepo.NewAIStateFileRepo(directory), aiTestKnowledge{}, infrarepo.NewAIResponsesRepo(server.URL+"/v1", "fixture-key", "gpt-6.1-sol"), true, "gpt-6.1-sol", 50)
	}
	app := makeApp()
	var picture bytes.Buffer
	_ = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 3)))
	cmd := AISendCommand{AdminID: 2, ConversationID: "conversation-00001", RequestID: "request-000000001", ContextMode: consts.AIContextGeneral, Attachments: []do.AIAttachment{{Name: "main.go", MediaType: "text/plain", Data: "package main // marker-attachment"}, {Name: "photo.png", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(picture.Bytes())}}}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	select {
	case input := <-requests:
		if !strings.Contains(input, "marker-attachment") || !strings.Contains(input, `"type":"input_image"`) || !strings.Contains(input, "data:image/jpeg;base64,") || strings.Contains(input, "软删除与作者 ID") {
			t.Fatal("missing attachment or leaked private knowledge")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("provider not called")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := app.Conversation(context.Background(), 2, cmd.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		if c.Messages[1].Status == consts.AIStatusCompleted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("answer not completed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	second := makeApp()
	c, err := second.Conversation(context.Background(), 2, cmd.ConversationID)
	if err != nil || len(c.Messages[0].Attachments) != 2 || c.Messages[0].Attachments[0].Data != cmd.Attachments[0].Data {
		t.Fatalf("attachment lost: %v", err)
	}
	if _, err := second.Conversation(context.Background(), 1, cmd.ConversationID); err == nil {
		t.Fatal("cross-account attachment exposed")
	}
	if _, err := second.Send(context.Background(), cmd); err != nil || calls.Load() != 1 {
		t.Fatalf("duplicate sent to provider: %v", err)
	}
	if err := second.DeleteConversation(context.Background(), 2, cmd.ConversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Conversation(context.Background(), 2, cmd.ConversationID); err == nil {
		t.Fatal("deleted attachment readable")
	}
}
