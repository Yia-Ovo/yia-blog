package convert

import (
	"blog-server/api/dto"
	"blog-server/app/result"
)

func AIBridgeAttachmentResultToDTO(value result.AIBridgeAttachment) dto.AIBridgeAttachment {
	output := dto.AIBridgeAttachment{ID: value.ID, Name: value.Name, MediaType: value.MediaType, Size: value.Size, SHA256: value.SHA256}

	return output
}

func AIBridgeClaimResultToDTO(value result.AIBridgeClaim) dto.AIBridgeClaim {
	output := dto.AIBridgeClaim{Job: AIBridgeJobResultToDTO(value.Job), Lease: value.Lease}

	return output
}

func AIBridgeJobResultToDTO(value result.AIBridgeJob) dto.AIBridgeJob {
	output := dto.AIBridgeJob{ID: value.ID, ThreadID: value.ThreadID, Content: value.Content, Status: value.Status, TurnID: value.TurnID, Message: value.Message, Executor: value.Executor, Answer: value.Answer, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, ReviewedAt: value.ReviewedAt}
	if value.Attachments != nil {
		output.Attachments = make([]dto.AIBridgeAttachment, len(value.Attachments))
		for i, item := range value.Attachments {
			output.Attachments[i] = AIBridgeAttachmentResultToDTO(item)
		}
	}
	return output
}

func AIBridgeOfflineHistoryResultToDTO(value result.AIBridgeOfflineHistory) dto.AIBridgeOfflineHistory {
	output := dto.AIBridgeOfflineHistory{}
	if value.Jobs != nil {
		output.Jobs = make([]dto.AIBridgeJob, len(value.Jobs))
		for i, item := range value.Jobs {
			output.Jobs[i] = AIBridgeJobResultToDTO(item)
		}
	}
	return output
}

func AIBridgePairResultToDTO(value result.AIBridgePair) dto.AIBridgePair {
	output := dto.AIBridgePair{Code: value.Code, ExpiresAt: value.ExpiresAt}

	return output
}

func AIBridgeRegistrationResultToDTO(value result.AIBridgeRegistration) dto.AIBridgeRegistration {
	output := dto.AIBridgeRegistration{DeviceID: value.DeviceID, Token: value.Token}

	return output
}

func AIBridgeViewResultToDTO(value result.AIBridgeView) dto.AIBridgeView {
	output := dto.AIBridgeView{DeviceID: value.DeviceID, DeviceName: value.DeviceName, Online: value.Online, LastSeen: value.LastSeen, ThreadIDs: value.ThreadIDs, FilesEnabled: value.FilesEnabled}
	if value.Jobs != nil {
		output.Jobs = make([]dto.AIBridgeJob, len(value.Jobs))
		for i, item := range value.Jobs {
			output.Jobs[i] = AIBridgeJobResultToDTO(item)
		}
	}
	return output
}

func aiBridgeResult(input any) (any, bool) {
	switch value := input.(type) {
	case result.AIBridgeAttachment:
		return AIBridgeAttachmentResultToDTO(value), true
	case *result.AIBridgeAttachment:
		if value == nil {
			return (*dto.AIBridgeAttachment)(nil), true
		}
		output := AIBridgeAttachmentResultToDTO(*value)
		return &output, true
	case []result.AIBridgeAttachment:
		if value == nil {
			return []dto.AIBridgeAttachment(nil), true
		}
		output := make([]dto.AIBridgeAttachment, len(value))
		for i, item := range value {
			output[i] = AIBridgeAttachmentResultToDTO(item)
		}
		return output, true
	case result.AIBridgeClaim:
		return AIBridgeClaimResultToDTO(value), true
	case *result.AIBridgeClaim:
		if value == nil {
			return (*dto.AIBridgeClaim)(nil), true
		}
		output := AIBridgeClaimResultToDTO(*value)
		return &output, true
	case []result.AIBridgeClaim:
		if value == nil {
			return []dto.AIBridgeClaim(nil), true
		}
		output := make([]dto.AIBridgeClaim, len(value))
		for i, item := range value {
			output[i] = AIBridgeClaimResultToDTO(item)
		}
		return output, true
	case result.AIBridgeJob:
		return AIBridgeJobResultToDTO(value), true
	case *result.AIBridgeJob:
		if value == nil {
			return (*dto.AIBridgeJob)(nil), true
		}
		output := AIBridgeJobResultToDTO(*value)
		return &output, true
	case []result.AIBridgeJob:
		if value == nil {
			return []dto.AIBridgeJob(nil), true
		}
		output := make([]dto.AIBridgeJob, len(value))
		for i, item := range value {
			output[i] = AIBridgeJobResultToDTO(item)
		}
		return output, true
	case result.AIBridgeOfflineHistory:
		return AIBridgeOfflineHistoryResultToDTO(value), true
	case *result.AIBridgeOfflineHistory:
		if value == nil {
			return (*dto.AIBridgeOfflineHistory)(nil), true
		}
		output := AIBridgeOfflineHistoryResultToDTO(*value)
		return &output, true
	case []result.AIBridgeOfflineHistory:
		if value == nil {
			return []dto.AIBridgeOfflineHistory(nil), true
		}
		output := make([]dto.AIBridgeOfflineHistory, len(value))
		for i, item := range value {
			output[i] = AIBridgeOfflineHistoryResultToDTO(item)
		}
		return output, true
	case result.AIBridgePair:
		return AIBridgePairResultToDTO(value), true
	case *result.AIBridgePair:
		if value == nil {
			return (*dto.AIBridgePair)(nil), true
		}
		output := AIBridgePairResultToDTO(*value)
		return &output, true
	case []result.AIBridgePair:
		if value == nil {
			return []dto.AIBridgePair(nil), true
		}
		output := make([]dto.AIBridgePair, len(value))
		for i, item := range value {
			output[i] = AIBridgePairResultToDTO(item)
		}
		return output, true
	case result.AIBridgeRegistration:
		return AIBridgeRegistrationResultToDTO(value), true
	case *result.AIBridgeRegistration:
		if value == nil {
			return (*dto.AIBridgeRegistration)(nil), true
		}
		output := AIBridgeRegistrationResultToDTO(*value)
		return &output, true
	case []result.AIBridgeRegistration:
		if value == nil {
			return []dto.AIBridgeRegistration(nil), true
		}
		output := make([]dto.AIBridgeRegistration, len(value))
		for i, item := range value {
			output[i] = AIBridgeRegistrationResultToDTO(item)
		}
		return output, true
	case result.AIBridgeView:
		return AIBridgeViewResultToDTO(value), true
	case *result.AIBridgeView:
		if value == nil {
			return (*dto.AIBridgeView)(nil), true
		}
		output := AIBridgeViewResultToDTO(*value)
		return &output, true
	case []result.AIBridgeView:
		if value == nil {
			return []dto.AIBridgeView(nil), true
		}
		output := make([]dto.AIBridgeView, len(value))
		for i, item := range value {
			output[i] = AIBridgeViewResultToDTO(item)
		}
		return output, true
	}
	return nil, false
}
