package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type AISharedFileRepo struct {
	directory string
	mu        sync.Mutex
}

func NewAISharedFileRepo(directory string) *AISharedFileRepo {
	return &AISharedFileRepo{directory: directory}
}
func (r *AISharedFileRepo) Update(ctx context.Context, id uint64, change func(*do.AISharedRecord) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == 0 || r.directory == "" {
		return errors.New("invalid shared record directory")
	}
	if err := os.MkdirAll(r.directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(r.directory)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid shared record directory")
	}
	path := filepath.Join(r.directory, fmt.Sprintf("admin-%d.json", id))
	stored := model.AISharedRecordModel{Version: 1, AdminID: id, Messages: []model.AISharedMessageModel{}}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() > consts.AISharedMaxBytes {
			return errors.New("invalid shared record file")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &stored) != nil || stored.Version != 1 || stored.AdminID != id || len(stored.Messages) > consts.AISharedMaxMessages {
			return errors.New("invalid shared record data")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	before, _ := json.Marshal(stored)
	record := do.AISharedRecord{AdminID: id, Revision: stored.Revision, Context: stored.Context, ContextHash: stored.ContextHash, Messages: []do.AISharedMessage{}}
	for _, m := range stored.Messages {
		record.Messages = append(record.Messages, do.AISharedMessage{ID: m.ID, Source: m.Source, Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
	}
	if err := change(&record); err != nil {
		return err
	}
	stored.Revision, stored.Context, stored.ContextHash = record.Revision, record.Context, record.ContextHash
	stored.Messages = []model.AISharedMessageModel{}
	for _, m := range record.Messages {
		stored.Messages = append(stored.Messages, model.AISharedMessageModel{ID: m.ID, Source: m.Source, Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
	}
	data, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if len(data) > consts.AISharedMaxBytes {
		return errors.New("shared record exceeds size limit")
	}
	if string(data) == string(before) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.CreateTemp(r.directory, ".shared-record-")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closed := file.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	return os.Rename(temp, path)
}
