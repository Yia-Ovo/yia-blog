package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreAtomicPersistenceNoTempLeftovers(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	_, err = store.Update(func(st *LocalState) error {
		st.Bindings["lnk_0123456789abcdef"] = Binding{
			LinkID:              "lnk_0123456789abcdef",
			ProjectID:           "yia-blog",
			WorkspaceID:         "ws_0123456789abcdef01234567",
			WorkspaceLabel:      "yia-blog (main)",
			LocalRoot:           dir,
			Engine:              "cc",
			NativeSessionID:     "sess_0001",
			InstanceID:          "inst_0123456789abcdef",
			Enabled:             true,
			SwitchEpoch:         1,
			LocalTranscriptPath: filepath.Join(dir, "local.jsonl"),
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Store.Update: %v", err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Store.Load: %v", err)
	}
	b, ok := loaded.Bindings["lnk_0123456789abcdef"]
	if !ok || !b.Enabled || b.LocalTranscriptPath != filepath.Join(dir, "local.jsonl") {
		t.Fatalf("loaded binding mismatch: %+v", b)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("unexpected temp file leftover: %s", e.Name())
		}
	}
}
