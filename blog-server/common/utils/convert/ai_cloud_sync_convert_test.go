package convert

import (
	"blog-server/domain/do"
	"encoding/json"
	"strings"
	"testing"
)

func TestCloudSyncMetadataDTOClearsEmptySnapshotAndClonesScore(t *testing.T) {
	view := &do.AICloudSyncView{MetadataComplete: true}
	raw, err := json.Marshal(AICloudSyncViewToDTO(view))
	if err != nil || !strings.Contains(string(raw), `"learning_records":[]`) || !strings.Contains(string(raw), `"project_memory":""`) || !strings.Contains(string(raw), `"metadata_complete":true`) {
		t.Fatalf("empty metadata protocol does not clear older snapshots: %s %v", raw, err)
	}
	score := 0
	view.LearningRecords = []do.AILearningRecord{{ID: "learning_record_0001", Score: &score}}
	result := AICloudSyncViewToDTO(view)
	*result.LearningRecords[0].Score = 90
	if score != 0 {
		t.Fatal("DTO score pointer modifies domain state")
	}
}
