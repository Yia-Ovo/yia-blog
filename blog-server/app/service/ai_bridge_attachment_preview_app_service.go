package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"container/list"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// AIBridgeAttachmentPreviewCommand 的 AdminID 来自管理员鉴权上下文，原会话和附件归属由 Domain 验证。
type AIBridgeAttachmentPreviewCommand struct {
	AdminID                uint64
	ThreadID, AttachmentID string
	Original               bool
	Variant                string
}

type bridgePreviewCacheEntry struct {
	key     string
	preview do.AIBridgeAttachmentPreview
}

// bridgePreviewCache 为私有桥接预览提供进程内严格有界 LRU 缓存（条目上限 + 总字节上限），
// 仅在实时鉴权与归属/过期校验通过后命中，不绕过任何权限边界。
type bridgePreviewCache struct {
	mu             sync.Mutex
	order          *list.List
	entries        map[string]*list.Element
	bytes          int
	validatedOrder *list.List
	validated      map[string]*list.Element
}

func newBridgePreviewCache() *bridgePreviewCache {
	return &bridgePreviewCache{
		order:          list.New(),
		entries:        map[string]*list.Element{},
		validatedOrder: list.New(),
		validated:      map[string]*list.Element{},
	}
}

func (c *bridgePreviewCache) get(key string) (do.AIBridgeAttachmentPreview, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return do.AIBridgeAttachmentPreview{}, false
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*bridgePreviewCacheEntry).preview, true
}

func (c *bridgePreviewCache) put(key string, preview do.AIBridgeAttachmentPreview) {
	size := len(preview.Data)
	if size == 0 || size > consts.AIBridgeAttachmentPreviewCacheMaxBytes/2 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		entry := elem.Value.(*bridgePreviewCacheEntry)
		c.bytes -= len(entry.preview.Data)
		entry.preview = preview
		c.bytes += size
		c.order.MoveToFront(elem)
	} else {
		elem := c.order.PushFront(&bridgePreviewCacheEntry{key: key, preview: preview})
		c.entries[key] = elem
		c.bytes += size
	}
	for len(c.entries) > consts.AIBridgeAttachmentPreviewCacheMaxEntries || c.bytes > consts.AIBridgeAttachmentPreviewCacheMaxBytes {
		back := c.order.Back()
		if back == nil {
			break
		}
		entry := back.Value.(*bridgePreviewCacheEntry)
		c.order.Remove(back)
		delete(c.entries, entry.key)
		c.bytes -= len(entry.preview.Data)
	}
}

func (c *bridgePreviewCache) isValidated(sha string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.validated[sha]
	if !ok {
		return false
	}
	c.validatedOrder.MoveToFront(elem)
	return true
}

func (c *bridgePreviewCache) markValidated(sha string) {
	if sha == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.validated[sha]; ok {
		c.validatedOrder.MoveToFront(elem)
		return
	}
	elem := c.validatedOrder.PushFront(sha)
	c.validated[sha] = elem
	for len(c.validated) > consts.AIBridgeAttachmentValidatedCacheMaxEntries {
		back := c.validatedOrder.Back()
		if back == nil {
			break
		}
		c.validatedOrder.Remove(back)
		delete(c.validated, back.Value.(string))
	}
}

func (c *bridgePreviewCache) evictFile(adminID uint64, fileID string) {
	prefix := fmt.Sprintf("%d|%s|", adminID, fileID)
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, elem := range c.entries {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		entry := elem.Value.(*bridgePreviewCacheEntry)
		c.order.Remove(elem)
		delete(c.entries, key)
		c.bytes -= len(entry.preview.Data)
	}
}

func (s *AIAppService) readBridgeState(ctx context.Context, adminID uint64, inspect func(*do.AIBridgeState) error) error {
	type bridgeStateReader interface {
		Read(context.Context, uint64, func(*do.AIBridgeState) error) error
	}
	if reader, ok := s.bridge.(bridgeStateReader); ok {
		return reader.Read(ctx, adminID, inspect)
	}
	return s.bridge.Update(ctx, adminID, inspect)
}

func (s *AIAppService) PreviewBridgeAttachment(ctx context.Context, command AIBridgeAttachmentPreviewCommand) (do.AIBridgeAttachmentPreview, error) {
	if _, _, err := s.bridgeOwner(ctx, command.AdminID); err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	variant, err := s.domain.ResolveBridgeAttachmentPreviewVariant(command.Variant, command.Original)
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, err
	}
	if s.bridgeFiles == nil || s.imports == nil {
		return do.AIBridgeAttachmentPreview{}, common.ParamErr.WithMsg("附件不存在、已过期或暂不可预览。")
	}
	imported, err := s.imports.Get(ctx, command.AdminID, command.ThreadID)
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	var file do.AIBridgeAttachment
	err = s.readBridgeState(ctx, command.AdminID, func(st *do.AIBridgeState) error {
		var err error
		file, err = s.domain.BridgeAttachmentForPreview(ctx, st, command.AdminID, imported, command.AttachmentID, time.Now())
		return err
	})
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	cacheKey := fmt.Sprintf("%d|%s|%s|%s", command.AdminID, file.ID, file.SHA256, variant)
	if variant != consts.AIBridgeAttachmentPreviewOriginal && s.previewCache != nil {
		if cached, ok := s.previewCache.get(cacheKey); ok {
			return cached, nil
		}
	}
	data, err := s.bridgeFiles.Read(ctx, command.AdminID, file)
	if errors.Is(err, repo.ErrAIBridgeAttachmentNotFound) {
		return do.AIBridgeAttachmentPreview{}, common.ParamErr.WithMsg("附件不存在、已过期或暂不可预览。")
	}
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	if variant == consts.AIBridgeAttachmentPreviewOriginal && s.previewCache != nil && s.previewCache.isValidated(file.SHA256) {
		preview, err := s.domain.BridgeAttachmentOriginalPreviewValidated(ctx, file, data)
		return preview, aiStorageError(err)
	}
	preview, err := s.domain.BridgeAttachmentImagePreviewVariant(ctx, file, data, variant)
	if err != nil {
		return do.AIBridgeAttachmentPreview{}, aiStorageError(err)
	}
	if s.previewCache != nil {
		s.previewCache.markValidated(file.SHA256)
		if variant != consts.AIBridgeAttachmentPreviewOriginal {
			s.previewCache.put(cacheKey, preview)
		}
	}
	return preview, nil
}

func (s *AIAppService) importedBridgeAttachments(ctx context.Context, imported *do.AIImportedThread, messages []do.AIMessage, output []dto.AIMessage) error {
	for i, message := range messages {
		output[i].ClientRequestID = message.RequestID
	}
	if s.bridge == nil {
		return nil
	}
	var associations map[string]do.AIBridgeMessageAttachments
	err := s.readBridgeState(ctx, imported.AdminID, func(st *do.AIBridgeState) error {
		var err error
		associations, err = s.domain.ImportedBridgeMessageAttachments(ctx, st, imported.AdminID, imported, messages)
		return err
	})
	if err != nil {
		return aiStorageError(err)
	}
	for i, message := range messages {
		association, found := associations[message.ID]
		if !found {
			continue
		}
		output[i].ClientRequestID = association.RequestID
		for _, file := range association.Attachments {
			output[i].BridgeAttachments = append(output[i].BridgeAttachments, convert.AIBridgeAttachmentToDTO(file))
		}
	}
	return nil
}
