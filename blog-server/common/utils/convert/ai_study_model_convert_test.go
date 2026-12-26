package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func studyModelFixture() *do.AIStudyMemory {
	stamp := time.Date(2026, 12, 17, 8, 9, 10, 123456789, time.FixedZone("source", 8*3600))
	return &do.AIStudyMemory{AdminID: 1, StudyID: "yia-blog:gx-police-ai-exam", ProjectID: "yia-blog", OriginLinkID: "study_model_link_0001", Revision: 3, Summary: "已确认摘要", Progress: "原用户进度", PendingQuestion: "当前接续题", ArchiveSHA256: strings.Repeat("a", 64), UpdatedAt: stamp, RecentTurns: []do.AIStudyTurn{{RequestID: "study_model_request01", ConversationID: "native-model-session01", Question: "完整旧问题 <tag>", Answer: "完整原回答 & 引号\"", CompletedAt: stamp}}, LastSaveRequestID: "private_save_request01", LastSaveHash: "private_save_hash", Archive: "transient-full-archive", ArchiveOnlyTurns: []do.AIStudyTurn{{Question: "transient-late-question"}}, ArchivedOnly: true}
}

func TestStudyModelRoundTripCopiesPersistentTurnsAndDropsTransientState(t *testing.T) {
	source := studyModelFixture()
	stored := AIStudyMemoryToModel(source)
	restored := AIModelToStudyMemory(stored)
	expected := *source
	expected.LastSaveRequestID, expected.LastSaveHash, expected.Archive = "", "", ""
	expected.ArchiveOnlyTurns, expected.ArchivedOnly = nil, false
	if !reflect.DeepEqual(expected, restored) {
		t.Fatalf("persistent round trip changed data: %+v", restored)
	}
	stored.RecentTurns[0].Question = "model change"
	if source.RecentTurns[0].Question == "model change" {
		t.Fatal("model aliases domain turns")
	}
	restored = AIModelToStudyMemory(stored)
	restored.RecentTurns[0].Answer = "domain change"
	if stored.RecentTurns[0].Answer == "domain change" {
		t.Fatal("restored domain aliases model turns")
	}
	if AIStudyMemoryToModel(nil).RecentTurns != nil {
		t.Fatal("nil source created a nonnil list")
	}
}

func TestStudyModelVersionOneCurrentJSONRetainsLegacyBytesAndListShape(t *testing.T) {
	for _, sample := range []struct {
		name  string
		turns []do.AIStudyTurn
	}{
		{"nil", nil}, {"empty", []do.AIStudyTurn{}}, {"complete", studyModelFixture().RecentTurns},
	} {
		t.Run(sample.name, func(t *testing.T) {
			source := studyModelFixture()
			source.RecentTurns = sample.turns
			stored := AIStudyMemoryToModel(source)
			if (stored.RecentTurns == nil) != (source.RecentTurns == nil) || (AIModelToStudyMemory(stored).RecentTurns == nil) != (source.RecentTurns == nil) {
				t.Fatal("nil and empty turn lists changed shape")
			}
			legacy, err := json.Marshal(struct {
				Version           int              `json:"version"`
				State             do.AIStudyMemory `json:"state"`
				LastSaveRequestID string           `json:"last_save_request_id"`
				LastSaveHash      string           `json:"last_save_hash"`
			}{1, *source, source.LastSaveRequestID, source.LastSaveHash})
			if err != nil {
				t.Fatal(err)
			}
			current, err := json.Marshal(struct {
				Version           int                      `json:"version"`
				State             model.AIStudyMemoryModel `json:"state"`
				LastSaveRequestID string                   `json:"last_save_request_id"`
				LastSaveHash      string                   `json:"last_save_hash"`
			}{1, stored, source.LastSaveRequestID, source.LastSaveHash})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(legacy, current) {
				t.Fatalf("version 1 current bytes changed:\nlegacy=%s\nmodel=%s", legacy, current)
			}
			stateJSON, err := json.Marshal(stored)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"transient-full-archive", "transient-late-question", "archive_only_turns", "archived_only", "last_save", "private_save"} {
				if strings.Contains(string(stateJSON), private) {
					t.Fatalf("model state leaked %q: %s", private, stateJSON)
				}
			}
		})
	}
}

func TestStudyTurnModelLegacyEventBytesKeepCommitDigest(t *testing.T) {
	turn := studyModelFixture().RecentTurns[0]
	legacy, err := json.Marshal(turn)
	if err != nil {
		t.Fatal(err)
	}
	current, err := json.Marshal(AIStudyTurnToModel(turn))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(legacy, current) || sha256.Sum256(legacy) != sha256.Sum256(current) {
		t.Fatalf("legacy event or commit SHA changed:\nlegacy=%s\nmodel=%s", legacy, current)
	}
	var stored model.AIStudyTurnModel
	if err := json.Unmarshal(legacy, &stored); err != nil {
		t.Fatal(err)
	}
	restored := AIModelToStudyTurn(stored)
	if restored.RequestID != turn.RequestID || restored.ConversationID != turn.ConversationID || restored.Question != turn.Question || restored.Answer != turn.Answer || !restored.CompletedAt.Equal(turn.CompletedAt) {
		t.Fatal("legacy event could not be restored")
	}
}
