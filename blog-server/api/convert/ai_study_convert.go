package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

// AIStudyMemoryToDTO 显式转换有界快照，原档和内部权限字段永不回传。
func AIStudyMemoryToDTO(value *do.AIStudyMemory, model string) dto.AIStudySnapshot {
	result := dto.AIStudySnapshot{RecentTurns: []dto.AIStudyTurn{}, Model: model}
	if value == nil {
		return result
	}
	result.OriginLinkID, result.Revision = value.OriginLinkID, value.Revision
	result.ArchivedOnly = value.ArchivedOnly
	result.StudyID, result.ProjectID = value.StudyID, value.ProjectID
	result.Summary, result.Progress, result.PendingQuestion = value.Summary, value.Progress, value.PendingQuestion
	result.ArchiveSHA256, result.UpdatedAt = value.ArchiveSHA256, value.UpdatedAt
	for _, turn := range value.RecentTurns {
		result.RecentTurns = append(result.RecentTurns, dto.AIStudyTurn{RequestID: turn.RequestID, ConversationID: turn.ConversationID, Question: turn.Question, Answer: turn.Answer, CompletedAt: turn.CompletedAt})
	}
	return result
}
