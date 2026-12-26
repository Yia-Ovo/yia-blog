package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"testing"
)

type studyBlockingProvider struct{ entered, release chan struct{} }

func (p *studyBlockingProvider) Reply(ctx context.Context, _ string, _ []do.AIModelMessage) (string, error) {
	p.entered <- struct{}{}
	select {
	case <-p.release:
		return "这一轮训练已完成。", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestAIStudyBusyRejectsParallelSameTopicAndReleasesAfterCompletion(t *testing.T) {
	app, _, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	p := &studyBlockingProvider{entered: make(chan struct{}, 2), release: make(chan struct{})}
	releaseActionChannel(t, p.release)
	app.ConfigureSol(p, AISolModelName)
	first := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_busy_chat_00001", RequestID: "study_busy_request001", Content: "第一轮训练", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	waitMessageActionSignal(t, p.entered, "first study model")
	second := first
	second.OriginLinkID, second.ConversationID, second.RequestID = links[1], "study_busy_chat_00002", "study_busy_request002"
	if _, err := app.Send(context.Background(), second); err == nil {
		t.Fatal("parallel model used same pending checkpoint")
	} else if errno, ok := err.(common.Errno); !ok || errno.Code != 429 {
		t.Fatal("parallel study did not return clear busy:", err)
	}
	close(p.release)
	waitMessageActionGeneration(t, app, first)
	if _, err := app.Send(context.Background(), second); err != nil {
		t.Fatal("study busy lease was not released:", err)
	}
	waitMessageActionGeneration(t, app, second)
	st, err := app.Study(context.Background(), 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentTurns) != 2 || st.RecentTurns[0].RequestID != first.RequestID || st.RecentTurns[1].RequestID != second.RequestID {
		t.Fatal("completed study order was not preserved")
	}
}
