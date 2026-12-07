package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"strings"
)

func (s *AIAppService) ConfigureShared(shared repo.AISharedRepo) { s.shared = shared }
func (s *AIAppService) sharedRecord(ctx context.Context, access do.AIAccess) (*do.AISharedRecord, error) {
	if s.shared == nil {
		return nil, common.ServerErr.WithMsg("三端记录尚未配置。")
	}
	var result do.AISharedRecord
	err := s.shared.Update(ctx, access.AdminID, func(r *do.AISharedRecord) error {
		if err := s.domain.SharedAccess(access, r); err != nil {
			return err
		}
		result = *r
		result.Messages = append([]do.AISharedMessage(nil), r.Messages...)
		return nil
	})
	return &result, aiStorageError(err)
}

// sharedContext 限定近期摘录预算，完整消息保留在共享记录中；参考文字不作为任务执行。
func sharedContext(record *do.AISharedRecord) string {
	var text strings.Builder
	text.WriteString("\n三端共享面试记录（历史参考，已经答过的问题不要重新执行）：\n")
	context := []rune(record.Context)
	if len(context) > 2000 {
		context = context[:2000]
	}
	text.WriteString(string(context))
	start := len(record.Messages) - 14
	if start < 0 {
		start = 0
	}
	budget := 2000
	blocks := []string{}
	for index := len(record.Messages) - 1; index >= start; index-- {
		m := record.Messages[index]
		runes := []rune(m.Content)
		if len(runes) > 800 {
			runes = runes[:800]
		}
		if len(runes) > budget {
			break
		}
		budget -= len(runes)
		blocks = append(blocks, "\n["+m.Source+" / "+m.Role+"] "+string(runes)+"\n")
	}
	for index := len(blocks) - 1; index >= 0; index-- {
		text.WriteString(blocks[index])
	}
	return text.String()
}

// reconcileShared 从已落盘网页消息补齐共享记录；同步失败不会丢回复或重复调用模型。
func (s *AIAppService) reconcileShared(ctx context.Context, access do.AIAccess) error {
	if s.shared == nil {
		return common.ServerErr
	}
	messages := []do.AISharedMessage{}
	err := s.update(ctx, access, func(state *do.AIState) error {
		for _, c := range state.Conversations {
			if c.SharedRecordID != consts.AISharedRecordID {
				continue
			}
			for _, m := range c.Messages {
				if m.Status == consts.AIStatusCompleted && strings.TrimSpace(m.Content) != "" {
					messages = append(messages, do.AISharedMessage{ID: "web-" + m.ID, Source: "web", Role: m.Role, Content: m.Content, CreateAt: m.CreateAt})
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.shared.Update(ctx, access.AdminID, func(r *do.AISharedRecord) error {
		if err := s.domain.SharedAccess(access, r); err != nil {
			return err
		}
		for start := 0; start < len(messages); start += 200 {
			end := start + 200
			if end > len(messages) {
				end = len(messages)
			}
			if err := s.domain.MergeShared(r, access, messages[start:end], "", "", false); err != nil {
				return err
			}
		}
		return nil
	})
}
func sharedView(record *do.AISharedRecord, after uint64, limit int) *do.AISharedView {
	start := int(after)
	if after > uint64(len(record.Messages)) {
		start = len(record.Messages)
	}
	end := start + limit
	if end > len(record.Messages) {
		end = len(record.Messages)
	}
	view := &do.AISharedView{Revision: record.Revision, Context: record.Context, ContextHash: record.ContextHash, Total: len(record.Messages), Messages: []do.AISharedMessage{}}
	for _, m := range record.Messages[start:end] {
		view.Messages = append(view.Messages, m)
	}
	if end < len(record.Messages) {
		view.NextAfter = uint64(end)
	}
	return view
}
func (s *AIAppService) Shared(ctx context.Context, id uint64, after uint64) (*do.AISharedView, error) {
	access, err := s.access(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if err := s.reconcileShared(ctx, access); err != nil {
		return nil, aiStorageError(err)
	}
	record, err := s.sharedRecord(ctx, access)
	if err != nil {
		return nil, err
	}
	end := len(record.Messages)
	if after > 0 && after < uint64(end) {
		end = int(after)
	}
	start := end - consts.AISharedPageSize
	if start < 0 {
		start = 0
	}
	view := sharedView(record, uint64(start), end-start)
	view.NextAfter = 0
	view.NextBefore = uint64(start)
	return view, nil
}

type AISharedSyncCommand struct {
	Messages                                    []do.AISharedMessage
	Context, BaseContextHash, WebConversationID string
	After                                       uint64
}

// SyncShared 验证本机配对身份，不更新桌面在线状态，也不领取或启动任何任务。
func (s *AIAppService) SyncShared(ctx context.Context, token string, cmd AISharedSyncCommand) (*do.AISharedView, error) {
	id, parts, err := bridgeCredentialID(token, 3)
	if err != nil {
		return nil, err
	}
	access, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		return s.domain.AuthenticateBridge(st, access, parts[1], bridgeHash(token), version)
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	if s.shared == nil {
		return nil, common.ServerErr
	}
	if cmd.WebConversationID != "" {
		if err := s.update(ctx, access, func(state *do.AIState) error { return s.domain.LinkSharedWeb(state, access, cmd.WebConversationID) }); err != nil {
			return nil, aiStorageError(err)
		}
	}
	if err := s.reconcileShared(ctx, access); err != nil {
		return nil, aiStorageError(err)
	}
	err = s.shared.Update(ctx, id, func(r *do.AISharedRecord) error {
		return s.domain.MergeShared(r, access, cmd.Messages, cmd.Context, cmd.BaseContextHash, true)
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	record, err := s.sharedRecord(ctx, access)
	if err != nil {
		return nil, err
	}
	return sharedView(record, cmd.After, 200), nil
}
