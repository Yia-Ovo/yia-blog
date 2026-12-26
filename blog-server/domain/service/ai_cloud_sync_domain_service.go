package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	cloudSyncDefaultLimit     = 40
	cloudSyncMaxLimit         = 100
	cloudSyncMaxPayloadBytes  = 128 << 10 // 软预算；完整会话不能在中间分页。
	cloudSyncHardPayloadBytes = 31 << 20  // 为 JSON 信封留出空间；客户端硬限 32MB。
)

type cloudSyncCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

func parseCloudSyncCursor(raw string) (cloudSyncCursor, error) {
	var cursor cloudSyncCursor
	if raw == "" {
		return cursor, nil
	}
	if len(raw) > 512 {
		return cursor, common.ParamErr
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.At.IsZero() || cursor.ID == "" || len(cursor.ID) > 128 || !utf8.ValidString(cursor.ID) {
		return cursor, common.ParamErr.WithMsg("云端同步游标无效。")
	}
	return cursor, nil
}

func formatCloudSyncCursor(at time.Time, id string) string {
	data, _ := json.Marshal(cloudSyncCursor{At: at.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(data)
}

func cloudSyncUpdatedAt(conversation do.AIConversation) time.Time {
	at := conversation.UpdateAt
	// 兼容旧状态没有会话更新时间的记录。
	for _, message := range conversation.Messages {
		if message.CreateAt.After(at) {
			at = message.CreateAt
		}
	}
	return at
}

func (s *AIDomainService) cloudSyncMetadata(access do.AIAccess, state *do.AIState) ([]do.AILearningRecord, string, error) {
	records, err := s.LearningRecords(state, access, "")
	if err != nil {
		return nil, "", err
	}
	if len(records) > aiLearningMaxRecords || !utf8.ValidString(state.Memory) || utf8.RuneCountInString(state.Memory) > 4000 {
		return nil, "", common.ParamErr.WithMsg("云端学习或记忆快照超出上限。")
	}
	total := 0
	for i := range records {
		record := &records[i]
		fields := []struct {
			text string
			max  int
		}{
			{record.Question, 4000}, {record.Answer, 12000},
			{record.Correction, 8000}, {record.NextStep, 2000},
		}
		for _, field := range fields {
			if !utf8.ValidString(field.text) || utf8.RuneCountInString(field.text) > field.max {
				return nil, "", common.ParamErr
			}
		}
		total += learningTextBytes(*record)
		if total > aiLearningMaxBytes {
			return nil, "", common.ParamErr.WithMsg("云端学习快照超出容量上限。")
		}
		record.Question = sharedSecretPattern.ReplaceAllString(record.Question, "[凭据已隐藏]")
		record.Answer = sharedSecretPattern.ReplaceAllString(record.Answer, "[凭据已隐藏]")
		record.Correction = sharedSecretPattern.ReplaceAllString(record.Correction, "[凭据已隐藏]")
		record.NextStep = sharedSecretPattern.ReplaceAllString(record.NextStep, "[凭据已隐藏]")
	}
	return records, sharedSecretPattern.ReplaceAllString(state.Memory, "[凭据已隐藏]"), nil
}

// BuildCloudSyncDelta 使用会话更新时间和 ID 的复合游标，整组导出已完成消息。
// 后完成的回复即使 CreateAt 没变，仍会因会话更新时间改变而回同步；完整学习和记忆快照不受游标限制。
func (s *AIDomainService) BuildCloudSyncDelta(access do.AIAccess, state *do.AIState, after time.Time, limit int, requestedCursor ...string) (*do.AICloudSyncView, error) {
	if err := s.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	if state == nil || state.AdminID != access.AdminID {
		return nil, common.PermissionErr
	}
	rawCursor := ""
	if len(requestedCursor) > 0 {
		rawCursor = requestedCursor[0]
	}
	if len(requestedCursor) > 1 {
		return nil, common.ParamErr
	}
	cursor, err := parseCloudSyncCursor(rawCursor)
	if err != nil {
		return nil, err
	}
	if rawCursor != "" {
		after = cursor.At
	}
	records, memory, err := s.cloudSyncMetadata(access, state)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = cloudSyncDefaultLimit
	}
	if limit > cloudSyncMaxLimit {
		limit = cloudSyncMaxLimit
	}
	view := &do.AICloudSyncView{
		Cursor: rawCursor, MetadataComplete: true, LearningRecords: records, ProjectMemory: memory,
		Conversations: []do.AICloudSyncConversation{}, LatestAt: after,
	}
	rawMetadata, err := json.Marshal(view)
	if err != nil || len(rawMetadata) > cloudSyncHardPayloadBytes {
		return nil, common.ParamErr.WithMsg("云端当前资料超出同步容量上限。")
	}

	type candidate struct {
		value     do.AIConversation
		updatedAt time.Time
	}
	conversations := []candidate{}
	for _, conversation := range state.Conversations {
		if conversation.ContextMode != consts.AIContextProject {
			continue
		}
		updatedAt := cloudSyncUpdatedAt(conversation)
		if updatedAt.IsZero() || updatedAt.Before(after) {
			continue
		}
		if updatedAt.Equal(after) && (rawCursor == "" || conversation.ID <= cursor.ID) {
			continue
		}
		conversations = append(conversations, candidate{value: conversation, updatedAt: updatedAt})
	}
	sort.SliceStable(conversations, func(i, j int) bool {
		if !conversations[i].updatedAt.Equal(conversations[j].updatedAt) {
			return conversations[i].updatedAt.Before(conversations[j].updatedAt)
		}
		return conversations[i].value.ID < conversations[j].value.ID
	})
	totalMessages, totalBytes := 0, 0
	for _, item := range conversations {
		conversation := item.value
		if len(conversation.Messages) > consts.AIMaxMessages {
			return nil, common.ParamErr.WithMsg("云端会话超过同步消息上限。")
		}
		matched := []do.AICloudSyncMessage{}
		conversationBytes := 0
		for _, message := range conversation.Messages {
			if message.Role != consts.AIRoleUser && message.Role != consts.AIRoleAssistant {
				continue
			}
			if message.Status != "" && message.Status != consts.AIStatusCompleted {
				continue
			}
			content := sharedSecretPattern.ReplaceAllString(message.Content, "[凭据已隐藏]")
			if strings.TrimSpace(content) == "" || message.CreateAt.IsZero() {
				continue
			}
			if !utf8.ValidString(content) || utf8.RuneCountInString(content) > consts.AIAnswerMaxRunes {
				return nil, common.ParamErr.WithMsg("云端消息超出同步文字上限。")
			}
			conversationBytes += len(content)
			matched = append(matched, do.AICloudSyncMessage{ID: message.ID, ModelKey: message.ModelKey, Role: message.Role, Content: content, CreateAt: message.CreateAt})
		}
		if totalMessages > 0 && (totalMessages+len(matched) > limit || totalBytes+conversationBytes > cloudSyncMaxPayloadBytes) {
			view.HasMore = true
			break
		}
		if len(matched) > 0 {
			exported := do.AICloudSyncConversation{ID: conversation.ID, Title: conversation.Title, ModelKey: conversation.ModelKey, UpdateAt: item.updatedAt, Messages: matched}
			view.Conversations = append(view.Conversations, exported)
			raw, marshalErr := json.Marshal(view)
			if marshalErr != nil {
				return nil, common.ParamErr
			}
			if len(raw) > cloudSyncHardPayloadBytes {
				view.Conversations = view.Conversations[:len(view.Conversations)-1]
				if totalMessages == 0 {
					return nil, common.ParamErr.WithMsg("完整会话超出同步容量上限，原始记录仍保留。")
				}
				view.HasMore = true
				break
			}
			totalMessages += len(matched)
			totalBytes += conversationBytes
		}
		// 无已完成消息也推进本次版本；以后完成回复会产生新的 UpdateAt。
		view.LatestAt = item.updatedAt
		view.Cursor = formatCloudSyncCursor(item.updatedAt, conversation.ID)
	}
	return view, nil
}
