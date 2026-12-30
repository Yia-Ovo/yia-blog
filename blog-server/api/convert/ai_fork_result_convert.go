package convert

import (
	"blog-server/api/dto"
	"blog-server/app/result"
)

func AIForkPlanResultToDTO(value result.AIForkPlan) dto.AIForkPlan {
	output := dto.AIForkPlan{ID: value.ID, SourceID: value.SourceID, Title: value.Title, ModelKey: value.ModelKey, Digest: value.Digest, SourceUpdatedAt: value.SourceUpdatedAt, CreatedAt: value.CreatedAt, TotalMessages: value.TotalMessages}
	if value.Messages != nil {
		output.Messages = make([]dto.AIMessage, len(value.Messages))
		for i, item := range value.Messages {
			output.Messages[i] = AIMessageResultToDTO(item)
		}
	}
	return output
}

func aiForkResult(input any) (any, bool) {
	switch value := input.(type) {
	case result.AIForkPlan:
		return AIForkPlanResultToDTO(value), true
	case *result.AIForkPlan:
		if value == nil {
			return (*dto.AIForkPlan)(nil), true
		}
		output := AIForkPlanResultToDTO(*value)
		return &output, true
	case []result.AIForkPlan:
		if value == nil {
			return []dto.AIForkPlan(nil), true
		}
		output := make([]dto.AIForkPlan, len(value))
		for i, item := range value {
			output[i] = AIForkPlanResultToDTO(item)
		}
		return output, true
	}
	return nil, false
}
