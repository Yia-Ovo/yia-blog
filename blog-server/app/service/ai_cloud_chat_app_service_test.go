package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"slices"
	"sync"
	"testing"
)

func TestCloudChatPCPhoneShareConversationModelAndSavedOriginals(t *testing.T) {
	app, sol, directory, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	ctx := context.Background()
	cmd := AICloudChatOpenCommand{OriginLinkID: links[0], StudyID: "gx-police-ai-exam"}
	first, err := app.DeviceOpenCloudChat(ctx, token, cmd)
	if err != nil || first.Conversation.ModelKey != "sol" {
		t.Fatalf("desktop failed to open real Sol route: %+v %v", first, err)
	}
	cmd.OriginLinkID = links[1]
	second, err := app.OpenCloudChat(ctx, 1, cmd)
	if err != nil || second.Conversation.ID != first.Conversation.ID {
		t.Fatalf("phone opened another chat: %+v %v", second, err)
	}
	send := AISendCommand{OriginLinkID: links[1], ConversationID: first.Conversation.ID, RequestID: "cloud_chat_request0001", Content: "第165题作答原文_TEST_END"}
	if _, err := app.DeviceSendCloudChat(ctx, token, send); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, AISendCommand{AdminID: 1, ConversationID: first.Conversation.ID, RequestID: send.RequestID})
	c, err := app.DeviceCloudChatConversation(ctx, token, links[0], first.Conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, m := range c.Messages {
		if m.ID == send.RequestID+"-a" {
			found = m.Status == "completed" && m.RequestID == send.RequestID && m.ModelKey == "sol" && m.Content != ""
		}
	}
	if !found || sol.calls.Load() != 1 {
		t.Fatal("actual model or shared answer missing")
	}
	event := readStudyEvent(t, directory, send.RequestID)
	if event.Question != send.Content || event.Answer == "" {
		t.Fatal("original answer not saved")
	}
	if _, err := app.DeviceSendCloudChat(ctx, token, send); err != nil {
		t.Fatal(err)
	}
	if sol.calls.Load() != 1 {
		t.Fatal("same request executed twice")
	}
	app.ConfigureGemini(sol, "neon-test")
	selected, err := app.SelectCloudChatModel(ctx, 1, AICloudChatModelCommand{ConversationID: c.ID, ModelKey: "gemini"})
	if err != nil || selected.ModelKey != "gemini" {
		t.Fatal(err)
	}
	cmd.ModelKey = ""
	resumed, err := app.DeviceOpenCloudChat(ctx, token, cmd)
	if err != nil || resumed.Conversation.ID != c.ID || resumed.Conversation.ModelKey != "gemini" {
		t.Fatalf("desktop did not receive phone model selection: %+v %v", resumed, err)
	}
}

func TestCloudChatConcurrentOpenDoesNotForkOrExecuteModel(t *testing.T) {
	app, provider, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			value, err := app.OpenCloudChat(context.Background(), 1, AICloudChatOpenCommand{OriginLinkID: links[i%2], StudyID: "gx-police-ai-exam"})
			if err != nil {
				errs <- err
				return
			}
			ids <- value.Conversation.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	id := ""
	for next := range ids {
		if id != "" && next != id {
			t.Fatal("concurrent open forked")
		}
		id = next
	}
	if provider.calls.Load() != 0 {
		t.Fatal("opening chat invoked model")
	}
}

func TestCloudChatDeviceRejectsRevokedCredentialsAndForeignProject(t *testing.T) {
	app, provider, _, links := newStudyTestApp(t)
	token := studyDeviceToken(t, app)
	opened, err := app.DeviceOpenCloudChat(context.Background(), token, AICloudChatOpenCommand{OriginLinkID: links[0]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeviceCloudChatConversation(context.Background(), "invalid", links[0], opened.Conversation.ID); err == nil {
		t.Fatal("bad credentials accepted")
	}
	if err := app.RevokeBridge(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeviceSelectCloudChatModel(context.Background(), token, AICloudChatModelCommand{OriginLinkID: links[0], ConversationID: opened.Conversation.ID, ModelKey: consts.AIModelSol}); err == nil {
		t.Fatal("revoked device accepted")
	}
	if provider.calls.Load() != 0 {
		t.Fatal("authentication failure invoked model")
	}
}

func TestRegisteredModelUsesAdapterAndSharesCooling(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	provider := modelHealthSuccessProvider("future actual answer")
	if err := app.ConfigureRegisteredModel(do.AIModelOption{ID: "future", Name: "Future", Model: "future-1"}, provider); err != nil {
		t.Fatal(err)
	}
	got := modelHealthGenerate(app, context.Background(), "future")
	if got.err != nil || got.answer != "future actual answer" || got.key != "future" || provider.count() != 1 {
		t.Fatalf("registered adapter not used: %+v", got)
	}
}

func TestCloudChatUnregisteredModelNeverCallsDefaultAdapter(t *testing.T) {
	app, provider, _, links := newStudyTestApp(t)
	opened, err := app.OpenCloudChat(context.Background(), 1, AICloudChatOpenCommand{OriginLinkID: links[0]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SelectCloudChatModel(context.Background(), 1, AICloudChatModelCommand{ConversationID: opened.Conversation.ID, ModelKey: "not-registered"}); err == nil {
		t.Fatal("unregistered selection accepted")
	}
	if _, err := app.Send(context.Background(), AISendCommand{AdminID: 1, ConversationID: opened.Conversation.ID, OriginLinkID: links[0], RequestID: "unknown_model_request01", Content: "test", ContextMode: "project", ModelKey: "not-registered"}); err == nil {
		t.Fatal("unregistered request accepted")
	}
	if provider.calls.Load() != 0 {
		t.Fatal("unknown model silently used default")
	}
}

func TestCloudChatNewDeviceLinkCanContinueAfterOldSourceWasRemoved(t *testing.T) {
	app, provider, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	opened, err := app.DeviceOpenCloudChat(context.Background(), token, AICloudChatOpenCommand{OriginLinkID: links[0], StudyID: "gx-police-ai-exam"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.projectLinks.Update(context.Background(), 1, func(st *do.ProjectLinkState) error {
		st.Links = slices.DeleteFunc(st.Links, func(link do.ProjectLink) bool { return link.LinkID == links[0] })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cmd := AISendCommand{OriginLinkID: links[1], ConversationID: opened.Conversation.ID, RequestID: "new_link_source_req01", Content: "使用新设备来源继续同一题"}
	value, err := app.DeviceSendCloudChat(context.Background(), token, cmd)
	if err != nil || value.ID != opened.Conversation.ID {
		t.Fatalf("accepted new source failed to return same chat: %+v %v", value, err)
	}
	waitMessageActionGeneration(t, app, AISendCommand{AdminID: 1, ConversationID: value.ID, RequestID: cmd.RequestID})
	if provider.calls.Load() != 1 {
		t.Fatal("new source lost or repeated the question")
	}
}
