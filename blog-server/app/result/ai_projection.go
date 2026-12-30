package result

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
)

func AIBridgeAttachmentFromDO(a do.AIBridgeAttachment) AIBridgeAttachment {
	return AIBridgeAttachment{ID: a.ID, Name: a.Name, MediaType: a.MediaType, Size: a.Size, SHA256: a.SHA256}
}

func AIBridgeJobFromDO(j do.AIBridgeJob) AIBridgeJob {
	executor := j.Executor
	if executor == "" {
		executor = consts.AIBridgeExecutorDesktop
	}
	v := AIBridgeJob{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, TurnID: j.TurnID, Message: j.Message, Executor: executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, ReviewedAt: j.ReviewedAt}
	for _, a := range j.Attachments {
		v.Attachments = append(v.Attachments, AIBridgeAttachmentFromDO(a))
	}
	return v
}

func AICodeJobFromDO(j do.AICodeJob) AICodeJob {
	return AICodeJob{ID: j.ID, Prompt: j.Prompt, ContextMode: j.ContextMode, Status: j.Status, Summary: j.Summary, Diff: j.Diff, Checks: j.Checks, Branch: j.Branch, URL: j.URL, TestsPassed: j.TestsPassed, ReviewDigest: j.ReviewDigest, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt}
}

func AIConversationFromDO(c do.AIConversation, includeMessages bool) AIConversation {
	v := AIConversation{ForkSnapshotID: c.ForkSnapshotID, ForkNotes: c.ForkNotes, SharedRecordID: c.SharedRecordID, ModelKey: c.ModelKey, ID: c.ID, ContextMode: c.ContextMode, OriginImportID: c.OriginImportID, Title: c.Title, UpdateAt: c.UpdateAt}
	v.OriginLinkID = c.OriginLinkID
	v.StudyID = c.StudyID
	v.OriginLinkProjectID = c.OriginLinkProjectID
	if !c.OriginLinkUpdatedAt.IsZero() {
		stamp := c.OriginLinkUpdatedAt
		v.OriginLinkUpdatedAt = &stamp
	}
	if includeMessages {
		v.Messages = []AIMessage{}
		for _, m := range c.Messages {
			x := AIMessage{ID: m.ID, ClientRequestID: m.RequestID, ModelKey: m.ModelKey, Role: m.Role, Content: m.Content, Status: m.Status, CreateAt: m.CreateAt, Sources: []AISource{}}
			for _, a := range m.Attachments {
				x.Attachments = append(x.Attachments, AIAttachment{Name: a.Name, MediaType: a.MediaType, Data: a.Data})
			}
			for _, src := range m.Sources {
				x.Sources = append(x.Sources, AISource{Path: src.Path, Line: src.Line, UpdatedAt: src.UpdatedAt, Excerpt: src.Excerpt})
			}
			v.Messages = append(v.Messages, x)
		}
	}
	return v
}
