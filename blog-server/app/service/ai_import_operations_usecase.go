package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/domain/do"
	"context"
)

func (s *aiImportUseCases) activeImportIDs(ctx context.Context, access do.AIAccess) (map[string]bool, error) {
	result := map[string]bool{}
	if !access.PrivateKnowledge || s.imports == nil {
		return result, nil
	}
	values, err := s.imports.List(ctx, access.AdminID)
	if err != nil {
		return nil, aiStorageError(err)
	}
	active, err := s.domain.ActiveImportedThreads(values, access)
	if err != nil {
		return nil, err
	}
	for _, value := range active {
		result[value.ID] = true
	}
	return result, nil
}

func (s *aiImportUseCases) ImportedThreads(ctx context.Context, adminID uint64) ([]appresult.AIImportedThread, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	result := []appresult.AIImportedThread{}
	if s.imports == nil {
		return result, nil
	}
	values, err := s.imports.List(ctx, adminID)
	if err != nil {
		return nil, aiStorageError(err)
	}
	active, err := s.domain.ActiveImportedThreads(values, access)
	if err != nil {
		return nil, err
	}
	for _, value := range active {
		result = append(result, appresult.AIImportedThread{ID: value.ID, Title: value.Title, UpdatedAt: value.UpdatedAt, Archived: value.Archived, CatalogUpdatedAt: value.CatalogUpdatedAt})
	}
	return result, nil
}

func (s *aiImportUseCases) ImportedThread(ctx context.Context, adminID uint64, id string, before int) (*appresult.AIImportedThread, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if s.imports == nil {
		return nil, common.ParamErr.WithMsg("本地历史尚未同步。")
	}
	value, err := s.imports.Get(ctx, adminID, id)
	if err != nil {
		return nil, aiStorageError(err)
	}
	if err := s.domain.ActiveImportedThread(value, access, true); err != nil {
		return nil, err
	}
	messages, next, err := s.domain.ImportedPage(value, access, before)
	if err != nil {
		return nil, err
	}
	conversation := appresult.AIConversationFromDO(do.AIConversation{Messages: messages}, true)
	if err := s.importedBridgeAttachments(ctx, value, messages, conversation.Messages); err != nil {
		return nil, err
	}
	return &appresult.AIImportedThread{ID: value.ID, Title: value.Title, UpdatedAt: value.UpdatedAt, Archived: value.Archived, CatalogUpdatedAt: value.CatalogUpdatedAt, TotalMessages: len(value.Messages), Messages: conversation.Messages, NextBefore: next}, nil
}

// SyncImportedThread 每次写入都重新取现行身份；客户端无法指定另一个管理员目录。
func (s *aiImportUseCases) SyncImportedThread(ctx context.Context, value do.AIImportedThread) error {
	access, err := s.access(ctx, value.AdminID)
	if err != nil {
		return err
	}
	if err := s.domain.ValidateImportedThread(&value, access, true); err != nil {
		return err
	}
	if s.imports == nil {
		return common.ServerErr.WithMsg("本地历史同步尚未配置。")
	}
	return aiStorageError(s.imports.Put(ctx, value))
}
