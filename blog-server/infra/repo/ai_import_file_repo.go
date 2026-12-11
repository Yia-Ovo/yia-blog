package repo

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/logger"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"
)

var aiImportID = regexp.MustCompile(`^[a-z0-9-]{16,64}$`)

const aiImportCatalogDirectory = ".catalogs"
const aiImportCatalogMaxEntries = 2000

// AIImportFileRepo 保存单进程同步副本；重复上传原子替换，不向静态目录导出。
type AIImportFileRepo struct {
	directory    string
	mu           sync.Mutex
	metadataMu   sync.Mutex
	metadata     map[string]aiImportMetadataCacheEntry
	readMetadata func(string) ([]byte, error)
}

func NewAIImportFileRepo(directory string) *AIImportFileRepo {
	return &AIImportFileRepo{directory: directory, metadata: make(map[string]aiImportMetadataCacheEntry), readMetadata: readAIImportMetadataBytes}
}

func (r *AIImportFileRepo) Get(ctx context.Context, adminID uint64, id string) (*do.AIImportedThread, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.directory == "" || adminID == 0 || !aiImportID.MatchString(id) {
		return nil, common.ParamErr
	}
	path := filepath.Join(r.directory, fmt.Sprintf("admin-%d", adminID), id+".json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, common.ParamErr.WithMsg("本地对话尚未同步或已移除。")
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > consts.AIImportMaxBytes {
		return nil, errors.New("invalid imported thread file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, consts.AIImportMaxBytes+1))
	if err != nil || len(data) > consts.AIImportMaxBytes {
		return nil, errors.New("imported thread exceeds size limit")
	}
	var stored model.AIImportedThreadModel
	if json.Unmarshal(data, &stored) != nil || stored.Version != 1 || stored.ID != id || len(stored.Messages) > consts.AIImportMaxMessages {
		return nil, errors.New("invalid imported thread format")
	}
	value := &do.AIImportedThread{AdminID: adminID, ID: id, Title: RedactAIKnowledge(stored.Title), Workspace: stored.Workspace, UpdatedAt: stored.UpdatedAt, Archived: stored.Archived, CatalogUpdatedAt: stored.CatalogUpdatedAt, Messages: []do.AIMessage{}}
	catalog, err := r.readCatalog(adminID)
	if err != nil {
		return nil, err
	}
	applyImportCatalog(value, catalog)
	for _, m := range stored.Messages {
		if (m.Role != "user" && m.Role != "assistant") || len(m.Content) > 100000 {
			return nil, errors.New("invalid imported message")
		}
		value.Messages = append(value.Messages, do.AIMessage{ID: m.ID, RequestID: m.RequestID, Role: m.Role, Content: RedactAIKnowledge(m.Content), Status: consts.AIStatusCompleted, CreateAt: m.CreateAt})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return value, nil
}

func (r *AIImportFileRepo) List(ctx context.Context, adminID uint64) ([]do.AIImportedThread, error) {
	result := []do.AIImportedThread{}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.directory == "" {
		return result, nil
	}
	if adminID == 0 {
		return nil, common.ParamErr
	}
	// 目录始终取当前可信快照；缓存正文元数据不能绕过目录损坏或归属校验。
	catalog, err := r.readCatalog(adminID)
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(r.directory, fmt.Sprintf("admin-%d", adminID))
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		r.pruneImportMetadata(adminID, nil)
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid imported thread directory")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	if len(entries) > consts.AIImportMaxThreads {
		return nil, errors.New("too many imported threads")
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.Type().IsRegular() && filepath.Ext(entry.Name()) == ".json" {
			id := entry.Name()[:len(entry.Name())-5]
			path := filepath.Join(directory, entry.Name())
			seen[path] = true
			value, cached, err := r.importMetadata(ctx, adminID, id, path)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if !cached {
					logger.Warn("[FILE] AI 导入记录元数据无法读取，暂不列出此记录", zap.Uint64("admin_id", adminID), zap.String("import_id", id), zap.Error(err))
				}
				continue
			}
			applyImportCatalog(&value, catalog)
			result = append(result, value)
		}
	}
	r.pruneImportMetadata(adminID, seen)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result, nil
}

func (r *AIImportFileRepo) Put(ctx context.Context, value do.AIImportedThread) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.directory == "" || value.AdminID == 0 || !aiImportID.MatchString(value.ID) {
		return common.ParamErr
	}
	if (value.Archived == nil) != value.CatalogUpdatedAt.IsZero() {
		return common.ParamErr
	}
	directory := filepath.Join(r.directory, fmt.Sprintf("admin-%d", value.AdminID))
	for _, dir := range []string{r.directory, directory} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("invalid imported thread directory")
		}
	}
	path := filepath.Join(directory, value.ID+".json")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("invalid imported thread target")
		}
		old, err := r.Get(ctx, value.AdminID, value.ID)
		if err != nil {
			return err
		}
		// 正文与目录分别比较水位，迟到正文和旧同步器不能复活已归档会话。
		archived, catalogTime := old.Archived, old.CatalogUpdatedAt
		if value.Archived != nil && value.CatalogUpdatedAt.After(catalogTime) {
			archived, catalogTime = value.Archived, value.CatalogUpdatedAt
		}
		if old.UpdatedAt.After(value.UpdatedAt) {
			value = *old
		}
		value.Archived, value.CatalogUpdatedAt = archived, catalogTime
	} else if errors.Is(err, os.ErrNotExist) {
		entries, err := os.ReadDir(directory)
		if err != nil {
			return err
		}
		if len(entries) >= consts.AIImportMaxThreads {
			return common.ParamErr.WithMsg("同步会话数量已达上限。")
		}
	} else {
		return err
	}
	catalog, err := r.readCatalog(value.AdminID)
	if err != nil {
		return err
	}
	applyImportCatalog(&value, catalog)
	stored := model.AIImportedThreadModel{Version: 1, ID: value.ID, Title: RedactAIKnowledge(value.Title), Workspace: value.Workspace, UpdatedAt: value.UpdatedAt, Archived: value.Archived, CatalogUpdatedAt: value.CatalogUpdatedAt, Messages: []model.AIMessageModel{}}
	for _, m := range value.Messages {
		stored.Messages = append(stored.Messages, model.AIMessageModel{ID: m.ID, RequestID: m.RequestID, Role: m.Role, Content: RedactAIKnowledge(m.Content), Status: consts.AIStatusCompleted, CreateAt: m.CreateAt})
	}
	data, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if len(data) > consts.AIImportMaxBytes {
		return common.ParamErr.WithMsg("同步会话超过 8MB，请减少历史范围。")
	}
	if current, err := os.ReadFile(path); err == nil && string(current) == string(data) {
		return nil
	}
	file, err := os.CreateTemp(directory, ".import-*")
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
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	r.invalidateImportMetadata(path)
	return nil
}

func (r *AIImportFileRepo) catalogPath(adminID uint64) string {
	// 旧版本按正文目录枚举 JSON；目录状态单独存放，回退时不改变旧读取和配额。
	return filepath.Join(r.directory, aiImportCatalogDirectory, fmt.Sprintf("admin-%d.json", adminID))
}

func applyImportCatalog(value *do.AIImportedThread, catalog model.AIImportCatalogModel) {
	if entry, exists := catalog.Entries[value.ID]; exists && !value.CatalogUpdatedAt.After(entry.ObservedAt) {
		archived := *entry.Archived
		value.Archived, value.CatalogUpdatedAt = &archived, entry.ObservedAt
	}
}

func (r *AIImportFileRepo) readCatalog(adminID uint64) (model.AIImportCatalogModel, error) {
	value := model.AIImportCatalogModel{Version: 1, AdminID: adminID, Entries: map[string]model.AIImportCatalogEntryModel{}}
	for _, directory := range []string{r.directory, filepath.Join(r.directory, aiImportCatalogDirectory)} {
		info, err := os.Lstat(directory)
		if errors.Is(err, os.ErrNotExist) {
			return value, nil
		}
		if err != nil {
			return value, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return value, errors.New("invalid import catalog directory")
		}
	}
	path := r.catalogPath(adminID)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return value, errors.New("invalid import catalog file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if len(data) > 1<<20 || json.Unmarshal(data, &value) != nil || value.Version != 1 || value.AdminID != adminID || value.Entries == nil || len(value.Entries) > aiImportCatalogMaxEntries {
		return value, errors.New("invalid import catalog data")
	}
	for id, entry := range value.Entries {
		if !aiImportID.MatchString(id) || entry.Archived == nil || entry.ObservedAt.IsZero() {
			return value, errors.New("invalid import catalog entry")
		}
	}
	return value, nil
}

// UpdateCatalog 与正文写入共用锁；先到的目录状态也会约束之后才上传的正文。
func (r *AIImportFileRepo) UpdateCatalog(ctx context.Context, adminID uint64, entries []do.AIImportCatalogEntry, observedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.directory == "" || adminID == 0 || observedAt.IsZero() || len(entries) == 0 || len(entries) > 100 {
		return common.ParamErr
	}
	directory := filepath.Join(r.directory, aiImportCatalogDirectory)
	for _, path := range []string{r.directory, directory} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("invalid imported thread directory")
		}
	}
	catalog, err := r.readCatalog(adminID)
	if err != nil {
		return err
	}
	changed := false
	seen := map[string]bool{}
	for _, entry := range entries {
		if !aiImportID.MatchString(entry.ID) || seen[entry.ID] {
			return common.ParamErr
		}
		seen[entry.ID] = true
		old, exists := catalog.Entries[entry.ID]
		if !exists || observedAt.After(old.ObservedAt) {
			archived := entry.Archived
			catalog.Entries[entry.ID] = model.AIImportCatalogEntryModel{Archived: &archived, ObservedAt: observedAt}
			changed = true
		}
	}
	if len(catalog.Entries) > aiImportCatalogMaxEntries {
		return common.ParamErr.WithMsg("本地会话目录已达上限。")
	}
	if !changed {
		return nil
	}
	data, err := json.Marshal(catalog)
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return errors.New("import catalog exceeds size limit")
	}
	file, err := os.CreateTemp(directory, ".catalog-*")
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
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(temp, r.catalogPath(adminID))
}
