package cloudsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

const maxConversationArchiveBytes = 8 << 20

// archiveConversation preserves complete synchronized records; active-handoff is only a bounded view.
func archiveConversation(dir string, incoming SyncConversation) error {
	if incoming.ID == "" {
		return errors.New("cloud conversation identity is missing")
	}
	digest := sha256.Sum256([]byte(incoming.ID))
	path := filepath.Join(dir, "conversations", hex.EncodeToString(digest[:])+".json")
	previous := SyncConversation{ID: incoming.ID}
	file, err := os.Open(path)
	if err == nil {
		raw, readErr := io.ReadAll(io.LimitReader(file, maxConversationArchiveBytes+1))
		_ = file.Close()
		if readErr != nil {
			return readErr
		}
		if len(raw) > maxConversationArchiveBytes {
			return errors.New("cloud conversation archive exceeds limit")
		}
		if json.Unmarshal(raw, &previous) != nil || previous.ID != incoming.ID {
			return errors.New("cloud conversation archive is invalid")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	messages := make(map[string]SyncMessage, len(previous.Messages)+len(incoming.Messages))
	for _, m := range previous.Messages {
		messages[m.ID] = m
	}
	for _, m := range incoming.Messages {
		if m.ID == "" {
			return errors.New("cloud message identity is missing")
		}
		messages[m.ID] = m
	}
	incoming.Messages = make([]SyncMessage, 0, len(messages))
	for _, m := range messages {
		incoming.Messages = append(incoming.Messages, m)
	}
	sort.Slice(incoming.Messages, func(i, j int) bool {
		a, b := incoming.Messages[i], incoming.Messages[j]
		if a.CreateAt.Equal(b.CreateAt) {
			return a.ID < b.ID
		}
		return a.CreateAt.Before(b.CreateAt)
	})
	raw, err := json.MarshalIndent(incoming, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > maxConversationArchiveBytes {
		return errors.New("cloud conversation archive exceeds limit; cursor was not advanced")
	}
	return atomicWriteFile(path, append(raw, '\n'), 0o600)
}
