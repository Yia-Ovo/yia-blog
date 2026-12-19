package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	cloudSyncDefaultLimit      = 40
	cloudSyncMaxLimit          = 100
	cloudSyncMaxMessageRunes   = 8000
	cloudSyncMaxPayloadBytes   = 128 << 10
)

// BuildCloudSyncDelta 按游标与预算筛选所有者在云端产生的 project 模式已完成问答，用于电脑开机增量回同步。
// 严格排除 general 通用闲聊、pending/failed 未完成消息，并执行凭据脱敏。
func (s *AIDomainService) BuildCloudSyncDelta(access do.AIAccess, st *do.AIState, after time.Time, limit int) (*do.AICloudSyncView, error) {
	if err := s.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if st == nil || st.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	if limit <= 0 {
		limit = cloudSyncDefaultLimit
	}
	if limit > cloudSyncMaxLimit {
		limit = cloudSyncMaxLimit
	}

	convs := make([]do.AIConversation, 0, len(st.Conversations))
	for _, conv := range st.Conversations {
		if conv.ContextMode != consts.AIContextProject {
			continue
		}
		convs = append(convs, conv)
	}
	sort.SliceStable(convs, func(i, j int) bool {
		if !convs[i].UpdateAt.Equal(convs[j].UpdateAt) {
			return convs[i].UpdateAt.Before(convs[j].UpdateAt)
		}
		return convs[i].ID < convs[j].ID
	})

	view := &do.AICloudSyncView{
		Conversations: make([]do.AICloudSyncConversation, 0),
		LatestAt:      after,
	}
	totalMsgs := 0
	totalBytes := 0

	for _, conv := range convs {
		var matched []do.AICloudSyncMessage
		for _, m := range conv.Messages {
			if m.Role != consts.AIRoleUser && m.Role != consts.AIRoleAssistant {
				continue
			}
			if m.Status != "" && m.Status != consts.AIStatusCompleted {
				continue
			}
			if m.CreateAt.IsZero() || !m.CreateAt.After(after) {
				continue
			}
			content := strings.TrimSpace(sharedSecretPattern.ReplaceAllString(m.Content, "[凭据已隐藏]"))
			if content == "" || !utf8.ValidString(content) {
				continue
			}
			if utf8.RuneCountInString(content) > cloudSyncMaxMessageRunes {
				runes := []rune(content)
				content = string(runes[:cloudSyncMaxMessageRunes]) + "…"
			}
			if totalMsgs >= limit || (totalMsgs > 0 && totalBytes+len(content) > cloudSyncMaxPayloadBytes) {
				view.HasMore = true
				break
			}
			totalMsgs++
			totalBytes += len(content)
			if m.CreateAt.After(view.LatestAt) {
				view.LatestAt = m.CreateAt
			}
			matched = append(matched, do.AICloudSyncMessage{
				ID:       m.ID,
				ModelKey: m.ModelKey,
				Role:     m.Role,
				Content:  content,
				CreateAt: m.CreateAt,
			})
		}
		if len(matched) > 0 {
			view.Conversations = append(view.Conversations, do.AICloudSyncConversation{
				ID:       conv.ID,
				Title:    conv.Title,
				ModelKey: conv.ModelKey,
				UpdateAt: conv.UpdateAt,
				Messages: matched,
			})
		}
		if view.HasMore {
			break
		}
	}

	return view, nil
}
