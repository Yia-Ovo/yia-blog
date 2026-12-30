package convert

import (
	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/domain/do"
)

func AIBridgeJobToDTO(j do.AIBridgeJob) dto.AIBridgeJob {
	executor := j.Executor
	if executor == "" {
		executor = consts.AIBridgeExecutorDesktop
	}
	v := dto.AIBridgeJob{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, TurnID: j.TurnID, Message: j.Message, Executor: executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, ReviewedAt: j.ReviewedAt}
	for _, a := range j.Attachments {
		v.Attachments = append(v.Attachments, AIBridgeAttachmentToDTO(a))
	}
	return v
}

func AIBridgeAttachmentToDTO(a do.AIBridgeAttachment) dto.AIBridgeAttachment {
	return dto.AIBridgeAttachment{ID: a.ID, Name: a.Name, MediaType: a.MediaType, Size: a.Size, SHA256: a.SHA256}
}
