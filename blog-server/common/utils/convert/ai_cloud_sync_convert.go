package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
	"time"
)

// AICloudSyncViewToDTO 保持空快照数组，明确表示本机应清除已有学习记录。
func AICloudSyncViewToDTO(view *do.AICloudSyncView) dto.AICloudSyncResp {
	result := dto.AICloudSyncResp{
		Cursor:           view.Cursor,
		MetadataComplete: view.MetadataComplete,
		ProjectMemory:    view.ProjectMemory,
		LearningRecords:  make([]dto.AILearningRecord, 0, len(view.LearningRecords)),
		Conversations:    make([]dto.AICloudSyncConversationDTO, 0, len(view.Conversations)),
		HasMore:          view.HasMore,
	}
	if !view.LatestAt.IsZero() {
		result.LatestAt = view.LatestAt.UTC().Format(time.RFC3339Nano)
	}
	for _, record := range view.LearningRecords {
		result.LearningRecords = append(result.LearningRecords, AILearningRecordToDTO(record))
	}
	for _, conversation := range view.Conversations {
		item := dto.AICloudSyncConversationDTO{
			ID: conversation.ID, Title: conversation.Title, ModelKey: conversation.ModelKey,
			UpdateAt: conversation.UpdateAt,
			Messages: make([]dto.AICloudSyncMessageDTO, 0, len(conversation.Messages)),
		}
		for _, message := range conversation.Messages {
			item.Messages = append(item.Messages, dto.AICloudSyncMessageDTO{
				ID: message.ID, ModelKey: message.ModelKey, Role: message.Role,
				Content: message.Content, CreateAt: message.CreateAt,
			})
		}
		result.Conversations = append(result.Conversations, item)
	}
	return result
}
