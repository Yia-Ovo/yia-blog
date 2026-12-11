package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

// aiImportMetadata 仅解码列表所需字段，正文仍由 Get 按完整规则读取。
type aiImportMetadata struct {
	Version          int       `json:"version"`
	ID               string    `json:"id"`
	Title            string    `json:"title"`
	Workspace        string    `json:"workspace"`
	UpdatedAt        time.Time `json:"updated_at"`
	Archived         *bool     `json:"archived,omitempty"`
	CatalogUpdatedAt time.Time `json:"catalog_updated_at,omitempty"`
}

type aiImportMetadataCacheEntry struct {
	adminID uint64
	info    os.FileInfo
	value   do.AIImportedThread
	err     error
}

func readAIImportMetadataBytes(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, consts.AIImportMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > consts.AIImportMaxBytes {
		return nil, errors.New("imported thread exceeds size limit")
	}
	return data, nil
}

func cloneAIImportMetadata(value do.AIImportedThread) do.AIImportedThread {
	if value.Archived != nil {
		archived := *value.Archived
		value.Archived = &archived
	}
	return value
}

func sameAIImportFile(left, right os.FileInfo) bool {
	return os.SameFile(left, right) && left.Size() == right.Size() && left.Mode() == right.Mode() && left.ModTime().Equal(right.ModTime())
}

func (r *AIImportFileRepo) importMetadata(ctx context.Context, adminID uint64, id, path string) (do.AIImportedThread, bool, error) {
	if !aiImportID.MatchString(id) {
		return do.AIImportedThread{}, false, errors.New("invalid imported thread identity")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return do.AIImportedThread{}, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > consts.AIImportMaxBytes {
		return do.AIImportedThread{}, false, errors.New("invalid imported thread file")
	}
	r.metadataMu.Lock()
	cached, exists := r.metadata[path]
	r.metadataMu.Unlock()
	if exists && cached.adminID == adminID && sameAIImportFile(cached.info, info) {
		return cloneAIImportMetadata(cached.value), true, cached.err
	}
	read := r.readMetadata
	if read == nil {
		read = readAIImportMetadataBytes
	}
	data, err := read(path)
	if err != nil {
		// 瞬时 IO 故障不缓存，下次读取同一文件也能自动恢复。
		return do.AIImportedThread{}, false, err
	}
	var stored aiImportMetadata
	err = json.Unmarshal(data, &stored)
	if err == nil && (stored.Version != 1 || stored.ID != id) {
		err = errors.New("invalid imported thread format")
	}
	if ctx.Err() != nil {
		return do.AIImportedThread{}, false, ctx.Err()
	}
	value := do.AIImportedThread{AdminID: adminID, ID: stored.ID, Title: RedactAIKnowledge(stored.Title), Workspace: stored.Workspace, UpdatedAt: stored.UpdatedAt, Archived: stored.Archived, CatalogUpdatedAt: stored.CatalogUpdatedAt}
	// 原始元数据不叠加目录状态；下一次列表仍需以当前目录决定能否访问。
	if current, statErr := os.Lstat(path); statErr == nil && sameAIImportFile(info, current) {
		r.metadataMu.Lock()
		if r.metadata == nil {
			r.metadata = make(map[string]aiImportMetadataCacheEntry)
		}
		if _, exists := r.metadata[path]; !exists && len(r.metadata) >= consts.AIImportMaxThreads {
			for key := range r.metadata {
				delete(r.metadata, key)
				break
			}
		}
		r.metadata[path] = aiImportMetadataCacheEntry{adminID: adminID, info: info, value: cloneAIImportMetadata(value), err: err}
		r.metadataMu.Unlock()
	}
	return value, false, err
}

func (r *AIImportFileRepo) invalidateImportMetadata(path string) {
	r.metadataMu.Lock()
	delete(r.metadata, path)
	r.metadataMu.Unlock()
}

func (r *AIImportFileRepo) pruneImportMetadata(adminID uint64, seen map[string]bool) {
	r.metadataMu.Lock()
	for path, cached := range r.metadata {
		if cached.adminID == adminID && !seen[path] {
			delete(r.metadata, path)
		}
	}
	r.metadataMu.Unlock()
}
