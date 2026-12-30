package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"context"
	"time"
)

func (s *aiBridgeUseCases) BridgeHeartbeat(ctx context.Context, token string, supportsAttachments ...bool) error {
	supports := len(supportsAttachments) > 0 && supportsAttachments[0]
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		return s.domain.SetBridgeAttachmentSupport(st, a, supports)
	})
}

func (s *aiBridgeUseCases) SyncBridgeThread(ctx context.Context, token string, value do.AIImportedThread) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, a do.AIAccess) error {
		value.AdminID = a.AdminID
		if err := s.domain.ValidateImportedThread(&value, a, true); err != nil {
			return err
		}
		if s.imports == nil {
			return common.ServerErr
		}
		if err := s.imports.Put(ctx, value); err != nil {
			return err
		}
		current, err := s.imports.Get(ctx, a.AdminID, value.ID)
		if err != nil {
			return err
		}
		return s.domain.RefreshBridgeImportedThread(st, a, current)
	})
}

// SyncBridgeCatalog 不读取或重放桌面历史；正文无法导出的旧会话仍可更新目录状态。
func (s *aiBridgeUseCases) SyncBridgeCatalog(ctx context.Context, token string, entries []do.AIImportCatalogEntry, observedAt time.Time) error {
	return s.bridgeDevice(ctx, token, func(st *do.AIBridgeState, access do.AIAccess) error {
		if err := s.domain.ValidateImportCatalog(access, entries, observedAt); err != nil {
			return err
		}
		if s.imports == nil {
			return common.ServerErr
		}
		if err := s.imports.UpdateCatalog(ctx, access.AdminID, entries, observedAt); err != nil {
			return err
		}
		for _, entry := range entries {
			value, err := s.imports.Get(ctx, access.AdminID, entry.ID)
			if err != nil {
				if cause, ok := err.(common.Errno); ok && cause.Code == common.ParamErr.Code {
					continue
				}
				return err
			}
			if err := s.domain.RefreshBridgeImportedThread(st, access, value); err != nil {
				return err
			}
		}
		return nil
	})
}
