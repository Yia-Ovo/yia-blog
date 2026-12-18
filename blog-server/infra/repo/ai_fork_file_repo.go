package repo

import (
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// AIForkFileRepo 保存不可覆盖的私有快照；限制每账号30份及64MB，不能进入公开静态目录。
type AIForkFileRepo struct {
	directory string
	mu        sync.Mutex
}

func NewAIForkFileRepo(directory string) *AIForkFileRepo {
	return &AIForkFileRepo{directory: directory}
}
func (r *AIForkFileRepo) path(admin uint64, id string) (string, error) {
	if r.directory == "" || admin == 0 || !aiImportID.MatchString(id) {
		return "", errors.New("invalid fork identity")
	}
	return filepath.Join(r.directory, fmt.Sprintf("admin-%d", admin), id+".json"), nil
}
func forkModel(value *do.AIForkSnapshot) model.AIForkSnapshotModel {
	m := convert.AIStateToModel(&do.AIState{Conversations: []do.AIConversation{{Messages: value.Source.Messages}, {Messages: value.Messages}}})
	return model.AIForkSnapshotModel{Version: 1, AdminID: value.AdminID, ID: value.ID, ModelKey: value.ModelKey, Digest: value.Digest, CreatedAt: value.CreatedAt, Source: model.AIImportedThreadModel{Version: 1, ID: value.Source.ID, Title: value.Source.Title, Workspace: value.Source.Workspace, UpdatedAt: value.Source.UpdatedAt, Archived: value.Source.Archived, CatalogUpdatedAt: value.Source.CatalogUpdatedAt, Messages: m.Conversations[0].Messages}, Messages: m.Conversations[1].Messages}
}
func (r *AIForkFileRepo) Get(ctx context.Context, admin uint64, id string) (*do.AIForkSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := r.path(admin, id)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, domainrepo.ErrAIForkNotFound
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > consts.AIImportMaxBytes+65536 {
		return nil, errors.New("invalid fork file")
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m model.AIForkSnapshotModel
	if json.Unmarshal(bytes, &m) != nil || m.Version != 1 || m.AdminID != admin || m.ID != id {
		return nil, errors.New("invalid fork snapshot")
	}
	s := convert.AIModelToState(model.AIStateModel{Version: 3, Conversations: []model.AIConversationModel{{Messages: m.Source.Messages}, {Messages: m.Messages}}})
	value := &do.AIForkSnapshot{AdminID: admin, ID: id, ModelKey: m.ModelKey, Digest: m.Digest, CreatedAt: m.CreatedAt, Source: do.AIImportedThread{AdminID: admin, ID: m.Source.ID, Title: m.Source.Title, Workspace: m.Source.Workspace, UpdatedAt: m.Source.UpdatedAt, Archived: m.Source.Archived, CatalogUpdatedAt: m.Source.CatalogUpdatedAt, Messages: s.Conversations[0].Messages}, Messages: s.Conversations[1].Messages}
	digest, err := do.AIForkDigest(value.Source)
	if err != nil || digest != value.Digest || len(value.Messages) > 12 || len(value.Messages) > len(value.Source.Messages) || len(value.Source.Messages) > consts.AIImportMaxMessages {
		return nil, errors.New("fork snapshot integrity failed")
	}
	for i, message := range value.Messages {
		expected := value.Source.Messages[len(value.Source.Messages)-len(value.Messages)+i]
		if message.ID != expected.ID || message.Role != expected.Role || message.Content != expected.Content || !message.CreateAt.Equal(expected.CreateAt) {
			return nil, errors.New("fork selection integrity failed")
		}
	}
	return value, ctx.Err()
}
func (r *AIForkFileRepo) Put(ctx context.Context, value *do.AIForkSnapshot) error {
	if value == nil {
		return errors.New("missing fork snapshot")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := r.path(value.AdminID, value.ID)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(path); err == nil {
		return errors.New("fork snapshot already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid fork directory")
	}
	bytes, err := json.Marshal(forkModel(value))
	if err != nil {
		return err
	}
	if len(bytes) > consts.AIImportMaxBytes+65536 {
		return errors.New("fork snapshot exceeds limit")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	total := int64(len(bytes))
	count := 0
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		count++
		total += info.Size()
	}
	if count >= 30 || total > 64<<20 {
		return errors.New("fork snapshot quota exceeded")
	}
	file, err := os.CreateTemp(dir, ".fork-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(bytes)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
