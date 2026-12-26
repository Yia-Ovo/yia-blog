package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	infrarepo "blog-server/infra/repo"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func studyDeviceToken(t *testing.T, app *AIAppService) string {
	t.Helper()
	app.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	pair, err := app.PairBridge(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := app.RegisterBridge(context.Background(), pair.Code, "版本训练电脑")
	if err != nil {
		t.Fatal(err)
	}
	return registered.Token
}

func readStudyEvent(t *testing.T, directory, requestID string) do.AIStudyTurn {
	t.Helper()
	var result do.AIStudyTurn
	found := false
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != requestID+".json" || filepath.Base(filepath.Dir(path)) != "events" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found = true
		return json.Unmarshal(raw, &result)
	})
	if err != nil || !found {
		t.Fatalf("completed event missing: found=%v err=%v", found, err)
	}
	return result
}

func assertStudyUnchanged(t *testing.T, before, after *do.AIStudyMemory) {
	t.Helper()
	copyAfter := *after
	copyAfter.ArchivedOnly = false
	if !reflect.DeepEqual(*before, copyAfter) {
		t.Fatalf("late device turn changed latest checkpoint:\nbefore=%+v\nafter=%+v", before, after)
	}
}

func TestAIStudyLateDeviceTurnArchivesWithoutReplacingPhoneCheckpoint(t *testing.T) {
	app, p, directory, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	ctx := context.Background()
	phone := AISendCommand{AdminID: 1, StudyID: "gx-police-ai-exam", OriginLinkID: links[0], ConversationID: "late_phone_chat_00001", RequestID: "late_phone_request001", Content: "手机刚完成的新题目", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, phone); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, phone)
	before, err := app.DeviceStudy(ctx, token, links[1])
	if err != nil {
		t.Fatal(err)
	}
	late := AIStudyTurnCommand{ExpectedRevision: 1, OriginLinkID: links[1], StudyID: before.StudyID, RequestID: "late_device_request01", ConversationID: "native-device-session01", Question: "旧电脑题目完整原文", Answer: "旧电脑回答完整原文"}
	after, err := app.DeviceStudyTurn(ctx, token, late)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ArchivedOnly || after.Revision != 2 || p.calls.Load() != 1 {
		t.Fatalf("late receipt or model execution incorrect: %+v calls=%d", after, p.calls.Load())
	}
	assertStudyUnchanged(t, before, after)
	event := readStudyEvent(t, directory, late.RequestID)
	if event.Question != late.Question || event.Answer != late.Answer || event.ConversationID != late.ConversationID {
		t.Fatal("late event lost original completed content:", event)
	}
	again, err := app.DeviceStudyTurn(ctx, token, late)
	if err != nil {
		t.Fatal(err)
	}
	if !again.ArchivedOnly {
		t.Fatal("late retry did not return archive-only receipt")
	}
	assertStudyUnchanged(t, before, again)
	if repeated := readStudyEvent(t, directory, late.RequestID); !reflect.DeepEqual(event, repeated) {
		t.Fatal("late retry rewrote immutable event or completion time")
	}
	latest, err := app.DeviceStudy(ctx, token, links[1])
	if err != nil {
		t.Fatal(err)
	}
	if latest.ArchivedOnly {
		t.Fatal("archive-only receipt leaked into future snapshot")
	}
	assertStudyUnchanged(t, before, latest)
}

func TestAIStudyDeviceTurnAtCurrentRevisionUpdatesCheckpoint(t *testing.T) {
	app, p, directory, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	cmd := AIStudyTurnCommand{ExpectedRevision: 1, OriginLinkID: links[1], StudyID: "gx-police-ai-exam", RequestID: "current_device_req01", ConversationID: "native-current-session01", Question: "当前电脑题目", Answer: "当前电脑真实回答"}
	result, err := app.DeviceStudyTurn(context.Background(), token, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if result.ArchivedOnly || result.Revision != 2 || len(result.RecentTurns) != 1 || result.RecentTurns[0].Question != cmd.Question || p.calls.Load() != 0 {
		t.Fatalf("current revision did not update checkpoint: %+v", result)
	}
	if event := readStudyEvent(t, directory, cmd.RequestID); event.Answer != cmd.Answer {
		t.Fatal("normal completed event missing")
	}
}

func TestAIStudyFutureDeviceRevisionIsRejectedWithoutChangingSnapshot(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	before, err := app.DeviceStudy(context.Background(), token, links[1])
	if err != nil {
		t.Fatal(err)
	}
	cmd := AIStudyTurnCommand{ExpectedRevision: before.Revision + 1, OriginLinkID: links[1], StudyID: before.StudyID, RequestID: "future_device_req001", ConversationID: "native-future-session01", Question: "未来版本问题", Answer: "未来版本回答"}
	if _, err := app.DeviceStudyTurn(context.Background(), token, cmd); err == nil {
		t.Fatal("future base revision accepted")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != 409 {
		t.Fatal("future revision did not return conflict:", err)
	}
	after, err := app.DeviceStudy(context.Background(), token, links[1])
	if err != nil {
		t.Fatal(err)
	}
	assertStudyUnchanged(t, before, after)
	if p.calls.Load() != 0 {
		t.Fatal("device upload executed a model")
	}
}

func TestAIStudyConflictingLateDeviceRequestCannotRewriteEvent(t *testing.T) {
	app, _, directory, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	ctx := context.Background()
	cmd := AIStudyTurnCommand{ExpectedRevision: 0, OriginLinkID: links[1], StudyID: "gx-police-ai-exam", RequestID: "conflict_device_req01", ConversationID: "native-conflict-session", Question: "第一份完整问题", Answer: "第一份真实回答"}
	first, err := app.DeviceStudyTurn(ctx, token, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !first.ArchivedOnly {
		t.Fatal("old revision zero did not archive only")
	}
	original := readStudyEvent(t, directory, cmd.RequestID)
	cmd.Answer = "同请求伪造的新回答"
	if _, err := app.DeviceStudyTurn(ctx, token, cmd); err == nil {
		t.Fatal("conflicting archived event accepted")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != 409 {
		t.Fatal("conflicting event did not return conflict:", err)
	}
	if current := readStudyEvent(t, directory, cmd.RequestID); !reflect.DeepEqual(original, current) {
		t.Fatal("conflicting replay rewrote original completed event")
	}
	after, err := app.DeviceStudy(ctx, token, links[1])
	if err != nil {
		t.Fatal(err)
	}
	first.ArchivedOnly = false
	assertStudyUnchanged(t, first, after)
}
