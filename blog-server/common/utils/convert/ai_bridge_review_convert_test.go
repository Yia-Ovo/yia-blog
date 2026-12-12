package convert

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBridgeReviewedAtRoundtripAndLegacyOmission(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	legacy := do.AIBridgeJob{ID: "legacy-review-001", Content: "original content", Status: consts.AIBridgeFailed, TurnID: "original-turn", Lease: "private-lease", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Minute)}
	reviewed := legacy
	reviewed.ID, reviewed.ReviewedAt = "reviewed-record-01", &now
	state := do.AIBridgeState{AdminID: 1, Jobs: []do.AIBridgeJob{legacy, reviewed}}
	stored := AIBridgeToModel(&state)
	if stored.Version != consts.AIBridgeStateVersion {
		t.Fatal("review metadata changed state schema version")
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Jobs []map[string]any }
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if _, present := body.Jobs[0]["reviewed_at"]; present || body.Jobs[1]["reviewed_at"] == nil {
		t.Fatal("legacy review metadata must be omitted and reviewed metadata preserved")
	}
	var disk model.AIBridgeModel
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	loaded := AIBridgeFromModel(disk)
	if !reflect.DeepEqual(loaded.Jobs, state.Jobs) {
		t.Fatal("review metadata or original task fields lost in file-model roundtrip")
	}
	for i, job := range loaded.Jobs {
		value := AIBridgeJobToDTO(job)
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "private-lease") || (i == 0 && strings.Contains(string(data), "reviewed_at")) || (i == 1 && (value.ReviewedAt == nil || !value.ReviewedAt.Equal(now))) {
			t.Fatal("DTO exposed lease or lost optional review metadata")
		}
		if value.Status != job.Status || value.Content != job.Content || value.TurnID != job.TurnID || !value.UpdatedAt.Equal(job.UpdatedAt) {
			t.Fatal("DTO changed original task fields")
		}
	}
}
