package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
)

// AIStudyTurnToModel 显式转换事件数据，不改变正文或时间。
func AIStudyTurnToModel(value do.AIStudyTurn) model.AIStudyTurnModel {
	return model.AIStudyTurnModel{RequestID: value.RequestID, ConversationID: value.ConversationID, Question: value.Question, Answer: value.Answer, CompletedAt: value.CompletedAt}
}

// AIModelToStudyTurn 从持久化事件恢复领域问答。
func AIModelToStudyTurn(value model.AIStudyTurnModel) do.AIStudyTurn {
	return do.AIStudyTurn{RequestID: value.RequestID, ConversationID: value.ConversationID, Question: value.Question, Answer: value.Answer, CompletedAt: value.CompletedAt}
}

// AIStudyMemoryToModel 只转换持久化字段，保留 nil 与空近期列表的历史语义。
func AIStudyMemoryToModel(value *do.AIStudyMemory) model.AIStudyMemoryModel {
	if value == nil {
		return model.AIStudyMemoryModel{}
	}
	result := model.AIStudyMemoryModel{AdminID: value.AdminID, StudyID: value.StudyID, ProjectID: value.ProjectID, OriginLinkID: value.OriginLinkID, Revision: value.Revision, Summary: value.Summary, Progress: value.Progress, PendingQuestion: value.PendingQuestion, ArchiveSHA256: value.ArchiveSHA256, UpdatedAt: value.UpdatedAt}
	if value.RecentTurns != nil {
		result.RecentTurns = make([]model.AIStudyTurnModel, len(value.RecentTurns))
		for i, turn := range value.RecentTurns {
			result.RecentTurns[i] = AIStudyTurnToModel(turn)
		}
	}
	return result
}

// AIModelToStudyMemory 恢复领域快照并分配独立列表，幂等键由仓储信封单独恢复。
func AIModelToStudyMemory(value model.AIStudyMemoryModel) do.AIStudyMemory {
	result := do.AIStudyMemory{AdminID: value.AdminID, StudyID: value.StudyID, ProjectID: value.ProjectID, OriginLinkID: value.OriginLinkID, Revision: value.Revision, Summary: value.Summary, Progress: value.Progress, PendingQuestion: value.PendingQuestion, ArchiveSHA256: value.ArchiveSHA256, UpdatedAt: value.UpdatedAt}
	if value.RecentTurns != nil {
		result.RecentTurns = make([]do.AIStudyTurn, len(value.RecentTurns))
		for i, turn := range value.RecentTurns {
			result.RecentTurns[i] = AIModelToStudyTurn(turn)
		}
	}
	return result
}
