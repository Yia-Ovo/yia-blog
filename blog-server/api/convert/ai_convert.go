package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

func AIConversationToDTO(c do.AIConversation, includeMessages bool) dto.AIConversation {
	v := dto.AIConversation{ForkSnapshotID: c.ForkSnapshotID, ForkNotes: c.ForkNotes, SharedRecordID: c.SharedRecordID, ModelKey: c.ModelKey, ID: c.ID, ContextMode: c.ContextMode, OriginImportID: c.OriginImportID, Title: c.Title, UpdateAt: c.UpdateAt}
	v.OriginLinkID = c.OriginLinkID
	v.StudyID = c.StudyID
	v.OriginLinkProjectID = c.OriginLinkProjectID
	if !c.OriginLinkUpdatedAt.IsZero() {
		stamp := c.OriginLinkUpdatedAt
		v.OriginLinkUpdatedAt = &stamp
	}
	if includeMessages {
		v.Messages = []dto.AIMessage{}
		for _, m := range c.Messages {
			x := dto.AIMessage{ID: m.ID, ClientRequestID: m.RequestID, ModelKey: m.ModelKey, Role: m.Role, Content: m.Content, Status: m.Status, CreateAt: m.CreateAt, Sources: []dto.AISource{}}
			for _, a := range m.Attachments {
				x.Attachments = append(x.Attachments, dto.AIAttachment{Name: a.Name, MediaType: a.MediaType, Data: a.Data})
			}
			for _, src := range m.Sources {
				x.Sources = append(x.Sources, dto.AISource{Path: src.Path, Line: src.Line, UpdatedAt: src.UpdatedAt, Excerpt: src.Excerpt})
			}
			v.Messages = append(v.Messages, x)
		}
	}
	return v
}
