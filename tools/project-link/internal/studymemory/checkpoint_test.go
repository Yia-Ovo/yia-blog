package studymemory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"yia-link/internal/protocol"
)

func TestStudyCheckpointUnknownReceiptRetainsExactPayloadAfterPhoneProgress(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 4
	a.snapshot.Summary = "phone 165"
	a.snapshot.PendingQuestion = "165待答"
	input := protocol.InputView{RequestID: "req_checkpoint_123456", Content: "长期记忆化"}
	a.saveAfterError = errors.New("synthetic receipt lost")
	_, _, err := c.SaveCommand(context.Background(), b, input)
	var pending *CheckpointPendingError
	if !errors.As(err, &pending) {
		t.Fatalf("receipt not retained: %v", err)
	}
	original := a.request
	a.snapshot.Revision = 8
	a.snapshot.Summary = "phone 200"
	a.snapshot.PendingQuestion = "201待答"
	a.saveAfterError = nil
	_, _, err = c.SaveCommand(context.Background(), b, input)
	if err != nil || a.request != original || a.snapshot.Revision != 8 || a.snapshot.PendingQuestion != "201待答" {
		t.Fatalf("checkpoint retry reset phone: %v", err)
	}
	if a.getCalls != 1 || a.saveCalls != 2 {
		t.Fatal("unknown retry rebuilt from latest state")
	}
	if _, err := os.Stat(filepath.Join(b.LocalRoot, c.checkpointPath(b, input.RequestID))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed checkpoint pending: %v", err)
	}
}

func TestStudyKnownFailedInputCanDiscardPreparationButPendingAnswerCannot(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 2
	input := protocol.InputView{RequestID: "req_discard_0123456789", Content: "165答案A"}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	if err := c.DiscardPrepared(b, input); err != nil {
		t.Fatal(err)
	}
	if _, err := c.prepared(b, input); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("known failed preparation retained: %v", err)
	}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	a.turnError = errors.New("synthetic offline")
	if err := c.RecordTurn(context.Background(), b, input, "completed answer"); err == nil {
		t.Fatal("missing pending answer")
	}
	if err := c.DiscardPrepared(b, input); err == nil {
		t.Fatal("pending answer preparation discarded")
	}
}

func TestStudyPreparationWithoutVerifiedSeedDoesNotInventInitialMemory(t *testing.T) {
	b, a, c := studyFixture(t)
	if _, err := c.PrepareInput(context.Background(), b, protocol.InputView{RequestID: "req_no_seed_01234567", Content: "继续"}); err == nil {
		t.Fatal("uninitialized study accepted")
	}
	if a.saveCalls != 0 || a.turnCalls != 0 {
		t.Fatal("invented initial history")
	}
}

func TestStudyPendingArchiveStillReadsLatestPhoneState(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 2
	input := protocol.InputView{RequestID: "req_pending_0123456789", Content: "165答案A"}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	a.turnError = errors.New("synthetic permanent conflict")
	if err := c.RecordTurn(context.Background(), b, input, "completed answer"); err == nil {
		t.Fatal("missing pending turn")
	}
	a.snapshot.Revision = 5
	a.snapshot.PendingQuestion = "手机168待答"
	latest, err := c.Refresh(context.Background(), b)
	if err == nil || latest == nil || latest.Revision != 5 || latest.PendingQuestion != "手机168待答" {
		t.Fatalf("latest phone state hidden: %+v %v", latest, err)
	}
	if _, err := c.PrepareInput(context.Background(), b, protocol.InputView{RequestID: "req_second_0123456789", Content: "继续"}); err == nil {
		t.Fatal("pending conflict allowed model preparation")
	}
}

func TestStudyAttachmentOnlyTurnPreservesSourceWithoutEmptyQuestion(t *testing.T) {
	b, a, c := studyFixture(t)
	a.snapshot.Revision = 3
	input := protocol.InputView{RequestID: "req_attachment_0123456", AttachmentIDs: []string{"att_original_0123456", "att_original_0123457"}}
	if _, err := c.PrepareInput(context.Background(), b, input); err != nil {
		t.Fatal(err)
	}
	if err := c.RecordTurn(context.Background(), b, input, "已完成图片题批改"); err != nil {
		t.Fatal(err)
	}
	request := a.turnRequests[0]
	if request.ExpectedRevision != 3 || request.Question != "用户提交附件。附件编号：att_original_0123456, att_original_0123457" || input.Content != "" {
		t.Fatalf("original attachment source lost: %+v", request)
	}
}
