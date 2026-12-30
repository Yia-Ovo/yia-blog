package convert

import (
	"blog-server/api/dto"
	"blog-server/app/result"
)

func AIAttachmentResultToDTO(value result.AIAttachment) dto.AIAttachment {
	output := dto.AIAttachment{Name: value.Name, MediaType: value.MediaType, Data: value.Data}

	return output
}

func AIConversationResultToDTO(value result.AIConversation) dto.AIConversation {
	output := dto.AIConversation{StudyID: value.StudyID, OriginLinkProjectID: value.OriginLinkProjectID, OriginLinkID: value.OriginLinkID, OriginLinkUpdatedAt: value.OriginLinkUpdatedAt, ForkSnapshotID: value.ForkSnapshotID, ForkNotes: value.ForkNotes, SharedRecordID: value.SharedRecordID, ModelKey: value.ModelKey, OriginImportID: value.OriginImportID, ContextMode: value.ContextMode, ID: value.ID, Title: value.Title, UpdateAt: value.UpdateAt}
	if value.Messages != nil {
		output.Messages = make([]dto.AIMessage, len(value.Messages))
		for i, item := range value.Messages {
			output.Messages[i] = AIMessageResultToDTO(item)
		}
	}
	return output
}

func AIImportedThreadResultToDTO(value result.AIImportedThread) dto.AIImportedThread {
	output := dto.AIImportedThread{ID: value.ID, Title: value.Title, UpdatedAt: value.UpdatedAt, Archived: value.Archived, CatalogUpdatedAt: value.CatalogUpdatedAt, TotalMessages: value.TotalMessages, NextBefore: value.NextBefore}
	if value.Messages != nil {
		output.Messages = make([]dto.AIMessage, len(value.Messages))
		for i, item := range value.Messages {
			output.Messages[i] = AIMessageResultToDTO(item)
		}
	}
	return output
}

func AIMessageResultToDTO(value result.AIMessage) dto.AIMessage {
	output := dto.AIMessage{ID: value.ID, ModelKey: value.ModelKey, Role: value.Role, Content: value.Content, Status: value.Status, CreateAt: value.CreateAt, ClientRequestID: value.ClientRequestID}
	if value.Sources != nil {
		output.Sources = make([]dto.AISource, len(value.Sources))
		for i, item := range value.Sources {
			output.Sources[i] = AISourceResultToDTO(item)
		}
	}
	if value.Attachments != nil {
		output.Attachments = make([]dto.AIAttachment, len(value.Attachments))
		for i, item := range value.Attachments {
			output.Attachments[i] = AIAttachmentResultToDTO(item)
		}
	}
	if value.BridgeAttachments != nil {
		output.BridgeAttachments = make([]dto.AIBridgeAttachment, len(value.BridgeAttachments))
		for i, item := range value.BridgeAttachments {
			output.BridgeAttachments[i] = AIBridgeAttachmentResultToDTO(item)
		}
	}
	return output
}

func AIModelOptionResultToDTO(value result.AIModelOption) dto.AIModelOption {
	output := dto.AIModelOption{ID: value.ID, Name: value.Name, Model: value.Model}

	return output
}

func AIOverviewResultToDTO(value result.AIOverview) dto.AIOverview {
	output := dto.AIOverview{ForkSnapshots: value.ForkSnapshots, Model: value.Model, Memory: value.Memory, ProjectMemory: value.ProjectMemory, DailyLimit: value.DailyLimit, Used: value.Used, KnowledgeDocuments: value.KnowledgeDocuments, PrivateKnowledgeEnabled: value.PrivateKnowledgeEnabled, WebSearchEnabled: value.WebSearchEnabled}
	if value.Models != nil {
		output.Models = make([]dto.AIModelOption, len(value.Models))
		for i, item := range value.Models {
			output.Models[i] = AIModelOptionResultToDTO(item)
		}
	}
	if value.Conversations != nil {
		output.Conversations = make([]dto.AIConversation, len(value.Conversations))
		for i, item := range value.Conversations {
			output.Conversations[i] = AIConversationResultToDTO(item)
		}
	}
	return output
}

func AISourceResultToDTO(value result.AISource) dto.AISource {
	output := dto.AISource{Excerpt: value.Excerpt, Path: value.Path, Line: value.Line, UpdatedAt: value.UpdatedAt}

	return output
}

func aiResult(input any) (any, bool) {
	switch value := input.(type) {
	case result.AIAttachment:
		return AIAttachmentResultToDTO(value), true
	case *result.AIAttachment:
		if value == nil {
			return (*dto.AIAttachment)(nil), true
		}
		output := AIAttachmentResultToDTO(*value)
		return &output, true
	case []result.AIAttachment:
		if value == nil {
			return []dto.AIAttachment(nil), true
		}
		output := make([]dto.AIAttachment, len(value))
		for i, item := range value {
			output[i] = AIAttachmentResultToDTO(item)
		}
		return output, true
	case result.AIConversation:
		return AIConversationResultToDTO(value), true
	case *result.AIConversation:
		if value == nil {
			return (*dto.AIConversation)(nil), true
		}
		output := AIConversationResultToDTO(*value)
		return &output, true
	case []result.AIConversation:
		if value == nil {
			return []dto.AIConversation(nil), true
		}
		output := make([]dto.AIConversation, len(value))
		for i, item := range value {
			output[i] = AIConversationResultToDTO(item)
		}
		return output, true
	case result.AIImportedThread:
		return AIImportedThreadResultToDTO(value), true
	case *result.AIImportedThread:
		if value == nil {
			return (*dto.AIImportedThread)(nil), true
		}
		output := AIImportedThreadResultToDTO(*value)
		return &output, true
	case []result.AIImportedThread:
		if value == nil {
			return []dto.AIImportedThread(nil), true
		}
		output := make([]dto.AIImportedThread, len(value))
		for i, item := range value {
			output[i] = AIImportedThreadResultToDTO(item)
		}
		return output, true
	case result.AIMessage:
		return AIMessageResultToDTO(value), true
	case *result.AIMessage:
		if value == nil {
			return (*dto.AIMessage)(nil), true
		}
		output := AIMessageResultToDTO(*value)
		return &output, true
	case []result.AIMessage:
		if value == nil {
			return []dto.AIMessage(nil), true
		}
		output := make([]dto.AIMessage, len(value))
		for i, item := range value {
			output[i] = AIMessageResultToDTO(item)
		}
		return output, true
	case result.AIModelOption:
		return AIModelOptionResultToDTO(value), true
	case *result.AIModelOption:
		if value == nil {
			return (*dto.AIModelOption)(nil), true
		}
		output := AIModelOptionResultToDTO(*value)
		return &output, true
	case []result.AIModelOption:
		if value == nil {
			return []dto.AIModelOption(nil), true
		}
		output := make([]dto.AIModelOption, len(value))
		for i, item := range value {
			output[i] = AIModelOptionResultToDTO(item)
		}
		return output, true
	case result.AIOverview:
		return AIOverviewResultToDTO(value), true
	case *result.AIOverview:
		if value == nil {
			return (*dto.AIOverview)(nil), true
		}
		output := AIOverviewResultToDTO(*value)
		return &output, true
	case []result.AIOverview:
		if value == nil {
			return []dto.AIOverview(nil), true
		}
		output := make([]dto.AIOverview, len(value))
		for i, item := range value {
			output[i] = AIOverviewResultToDTO(item)
		}
		return output, true
	case result.AISource:
		return AISourceResultToDTO(value), true
	case *result.AISource:
		if value == nil {
			return (*dto.AISource)(nil), true
		}
		output := AISourceResultToDTO(*value)
		return &output, true
	case []result.AISource:
		if value == nil {
			return []dto.AISource(nil), true
		}
		output := make([]dto.AISource, len(value))
		for i, item := range value {
			output[i] = AISourceResultToDTO(item)
		}
		return output, true
	}
	return nil, false
}
