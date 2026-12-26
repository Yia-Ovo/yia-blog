package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"time"
)

func learningScore(v *int) *int {
	if v == nil {
		return nil
	}
	copy := *v
	return &copy
}
func learningTime(v *time.Time) *time.Time {
	if v == nil {
		return nil
	}
	copy := *v
	return &copy
}

func AILearningRecordToDTO(v do.AILearningRecord) dto.AILearningRecord {
	return dto.AILearningRecord{ID: v.ID, ConversationID: v.ConversationID, Question: v.Question, Answer: v.Answer, Correction: v.Correction, Score: learningScore(v.Score), NextStep: v.NextStep, ReviewAt: learningTime(v.ReviewAt), UpdatedAt: v.UpdatedAt}
}
func AILearningRecordToModel(v do.AILearningRecord) model.AILearningRecordModel {
	return model.AILearningRecordModel{ID: v.ID, ConversationID: v.ConversationID, Question: v.Question, Answer: v.Answer, Correction: v.Correction, Score: learningScore(v.Score), NextStep: v.NextStep, ReviewAt: learningTime(v.ReviewAt), UpdatedAt: v.UpdatedAt}
}
func AIModelToLearningRecord(v model.AILearningRecordModel) do.AILearningRecord {
	return do.AILearningRecord{ID: v.ID, ConversationID: v.ConversationID, Question: v.Question, Answer: v.Answer, Correction: v.Correction, Score: learningScore(v.Score), NextStep: v.NextStep, ReviewAt: learningTime(v.ReviewAt), UpdatedAt: v.UpdatedAt}
}
