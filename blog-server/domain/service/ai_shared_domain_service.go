package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var sharedIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,128}$`)
var sharedSecretPattern = regexp.MustCompile(`(?i)sk-[a-z0-9_-]{12,}|eyJ[a-z0-9_-]{10,}\.[a-z0-9_-]{10,}\.[a-z0-9_-]{10,}|(?:api[_-]?key|password|secret|authorization|(?:access|refresh)[_-]?token)\s*[:=]\s*["']?(?:Bearer\s+)?[a-z0-9_./+-]{16,}`)

// SharedAccess 三端共享消息始终属于现行超管和私人资料白名单。
func (s *AIDomainService) SharedAccess(access do.AIAccess, record *do.AISharedRecord) error {
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if record == nil || record.AdminID != access.AdminID {
		return common.PermissionErr
	}
	return nil
}

// MergeShared 以稳定 ID 去重；同一 ID 内容变化时拒绝整批，保留原记录供核对。
func (s *AIDomainService) MergeShared(record *do.AISharedRecord, access do.AIAccess, incoming []do.AISharedMessage, contextText, baseHash string, desktop bool) error {
	if err := s.SharedAccess(access, record); err != nil {
		return err
	}
	if len(incoming) > 200 || len(contextText) > 100000 || !utf8.ValidString(contextText) {
		return common.ParamErr
	}
	seen := make(map[string]do.AISharedMessage, len(record.Messages))
	for _, m := range record.Messages {
		seen[m.ID] = m
	}
	added := []do.AISharedMessage{}
	for _, m := range incoming {
		m.Content = sharedSecretPattern.ReplaceAllString(m.Content, "[凭据已隐藏]")
		if !sharedIDPattern.MatchString(m.ID) || (m.Role != consts.AIRoleUser && m.Role != consts.AIRoleAssistant) || m.CreateAt.IsZero() || !utf8.ValidString(m.Content) || len(m.Content) > 100000 || strings.TrimSpace(m.Content) == "" {
			return common.ParamErr
		}
		if desktop && m.Source != "codex" && m.Source != "claude" || !desktop && m.Source != "web" {
			return common.PermissionErr
		}
		if old, ok := seen[m.ID]; ok {
			if old.Source != m.Source || old.Role != m.Role || old.Content != m.Content || !old.CreateAt.Equal(m.CreateAt) {
				return common.ParamErr.WithMsg("共享消息编号已存在且内容不同，请核对来源；原记录已保留。")
			}
			continue
		}
		seen[m.ID] = m
		added = append(added, m)
	}
	if len(record.Messages)+len(added) > consts.AISharedMaxMessages {
		return common.ParamErr.WithMsg("共享记录已达上限，请先归档。")
	}
	contextHash := record.ContextHash
	if contextText != "" {
		if !desktop {
			return common.PermissionErr
		}
		contextText = sharedSecretPattern.ReplaceAllString(contextText, "[凭据已隐藏]")
		digest := sha256.Sum256([]byte(contextText))
		contextHash = hex.EncodeToString(digest[:])
		if contextHash != record.ContextHash && baseHash != record.ContextHash {
			return common.ParamErr.WithMsg("面试笔记版本已更新，请先读取新版本后再同步。")
		}
	}
	if len(added) == 0 && contextHash == record.ContextHash {
		return nil
	}
	if contextText != "" {
		record.Context, record.ContextHash = contextText, contextHash
	}
	record.Messages = append(record.Messages, added...)
	sort.SliceStable(record.Messages, func(i, j int) bool {
		a, b := record.Messages[i], record.Messages[j]
		if a.CreateAt.Equal(b.CreateAt) {
			if a.Role != b.Role {
				return a.Role == consts.AIRoleUser
			}
			return a.ID < b.ID
		}
		return a.CreateAt.Before(b.CreateAt)
	})
	record.Revision++
	return nil
}

// BindSharedConversation 共享历史只是参考上下文；本轮仍由网页所选模型回答。
func (s *AIDomainService) BindSharedConversation(state *do.AIState, access do.AIAccess, id, sharedID string, record *do.AISharedRecord) error {
	if sharedID == "" {
		for _, c := range state.Conversations {
			if c.ID == id && c.SharedRecordID != "" {
				return common.ParamErr.WithMsg("共享会话必须从三端面试入口继续。")
			}
		}
		return nil
	}
	if sharedID != consts.AISharedRecordID || state.AdminID != access.AdminID {
		return common.ParamErr
	}
	if err := s.SharedAccess(access, record); err != nil {
		return err
	}
	for i := range state.Conversations {
		c := &state.Conversations[i]
		if c.ID != id {
			continue
		}
		if c.SharedRecordID != sharedID || c.ContextMode != consts.AIContextProject {
			return common.ParamErr
		}
		return nil
	}
	if len(state.Conversations) >= consts.AIMaxConversations {
		return common.ParamErr.WithMsg("对话数量已达上限，请先整理旧对话。")
	}
	state.Conversations = append(state.Conversations, do.AIConversation{ID: id, SharedRecordID: sharedID, ContextMode: consts.AIContextProject, Title: "三端面试", Messages: []do.AIMessage{}})
	return nil
}

// LinkSharedWeb 只有资料所有者可将自己已有的项目网页会话纳入共享记录。
func (s *AIDomainService) LinkSharedWeb(state *do.AIState, access do.AIAccess, id string) error {
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	c, err := s.Conversation(state, access.AdminID, id)
	if err != nil {
		return err
	}
	if c.ContextMode != consts.AIContextProject || c.OriginImportID != "" {
		return common.ParamErr
	}
	c.SharedRecordID = consts.AISharedRecordID
	return nil
}
