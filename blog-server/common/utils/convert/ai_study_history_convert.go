package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
	"slices"
)

// AIStudyHistoryToDTO 显式转换原文只读页，不暴露持久化内部字段。
func AIStudyHistoryToDTO(value *do.AIStudyHistoryPage) *dto.AIStudyHistoryPage {
	if value == nil {
		return nil
	}
	result := &dto.AIStudyHistoryPage{Revision: value.Revision, StudyID: value.StudyID, ArchiveSHA256: value.ArchiveSHA256, NextCursor: value.NextCursor, HasMore: value.HasMore, Complete: value.Complete, Turns: []dto.AIStudyTurn{}, ArchiveBlocks: []dto.AIStudyArchiveBlock{}, Unloaded: []dto.AIStudyHistoryUnloaded{}}
	for _, turn := range value.Turns {
		result.Turns = append(result.Turns, dto.AIStudyTurn{RequestID: turn.RequestID, ConversationID: turn.ConversationID, Question: turn.Question, Answer: turn.Answer, CompletedAt: turn.CompletedAt})
	}
	for _, block := range value.ArchiveBlocks {
		result.ArchiveBlocks = append(result.ArchiveBlocks, dto.AIStudyArchiveBlock{ID: block.ID, Source: block.Source, Role: block.Role, Model: block.Model, Body: block.Body, CreatedAt: block.CreatedAt, QuestionNumbers: slices.Clone(block.QuestionNumbers), RelatedQuestionNumbers: slices.Clone(block.RelatedQuestionNumbers)})
	}
	for _, unloaded := range value.Unloaded {
		result.Unloaded = append(result.Unloaded, dto.AIStudyHistoryUnloaded{ID: unloaded.ID, Source: unloaded.Source, Reason: unloaded.Reason})
	}
	return result
}
