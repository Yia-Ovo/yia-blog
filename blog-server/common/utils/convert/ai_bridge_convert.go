package convert

import (
	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/infra/model"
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

func bridgeAttachmentToModel(a do.AIBridgeAttachment) model.AIBridgeAttachmentModel {
	return model.AIBridgeAttachmentModel{ID: a.ID, Name: a.Name, MediaType: a.MediaType, SHA256: a.SHA256, AdminID: a.AdminID, ThreadID: a.ThreadID, JobID: a.JobID, Size: a.Size, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt}
}

func bridgeAttachmentFromModel(a model.AIBridgeAttachmentModel) do.AIBridgeAttachment {
	return do.AIBridgeAttachment{ID: a.ID, Name: a.Name, MediaType: a.MediaType, SHA256: a.SHA256, AdminID: a.AdminID, ThreadID: a.ThreadID, JobID: a.JobID, Size: a.Size, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt}
}

func AIBridgeToModel(s *do.AIBridgeState) model.AIBridgeModel {
	d := s.Device
	v := model.AIBridgeModel{Version: consts.AIBridgeStateVersion, AdminID: s.AdminID, PairHash: s.PairHash, PairUntil: s.PairUntil, Day: s.Day, Requests: s.Requests, Threads: s.Threads, Jobs: []model.AIBridgeJobModel{}, Device: model.AIBridgeDeviceModel{ID: d.ID, Name: d.Name, TokenHash: d.TokenHash, TokenVersion: d.TokenVersion, CreatedAt: d.CreatedAt, LastSeen: d.LastSeen}}
	for _, j := range s.Jobs {
		v.Jobs = append(v.Jobs, model.AIBridgeJobModel{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, Lease: j.Lease, TurnID: j.TurnID, Message: j.Message, Executor: j.Executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, ReviewedAt: j.ReviewedAt, LeaseUntil: j.LeaseUntil})
	}
	v.PairVersion = s.PairVersion
	v.Device.SupportsAttachments = d.SupportsAttachments
	for _, a := range s.Attachments {
		v.Attachments = append(v.Attachments, bridgeAttachmentToModel(a))
	}
	for i, j := range s.Jobs {
		for _, a := range j.Attachments {
			v.Jobs[i].Attachments = append(v.Jobs[i].Attachments, bridgeAttachmentToModel(a))
		}
	}
	return v
}

func AIBridgeFromModel(s model.AIBridgeModel) do.AIBridgeState {
	d := s.Device
	v := do.AIBridgeState{AdminID: s.AdminID, PairHash: s.PairHash, PairUntil: s.PairUntil, Day: s.Day, Requests: s.Requests, Threads: s.Threads, Jobs: []do.AIBridgeJob{}, Device: do.AIBridgeDevice{ID: d.ID, Name: d.Name, TokenHash: d.TokenHash, TokenVersion: d.TokenVersion, CreatedAt: d.CreatedAt, LastSeen: d.LastSeen}}
	if v.Threads == nil {
		v.Threads = map[string]string{}
	}
	v.PairVersion = s.PairVersion
	v.Device.SupportsAttachments = d.SupportsAttachments
	for _, j := range s.Jobs {
		v.Jobs = append(v.Jobs, do.AIBridgeJob{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, Lease: j.Lease, TurnID: j.TurnID, Message: j.Message, Executor: j.Executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, ReviewedAt: j.ReviewedAt, LeaseUntil: j.LeaseUntil})
	}
	for _, a := range s.Attachments {
		v.Attachments = append(v.Attachments, bridgeAttachmentFromModel(a))
	}
	for i, j := range s.Jobs {
		for _, a := range j.Attachments {
			v.Jobs[i].Attachments = append(v.Jobs[i].Attachments, bridgeAttachmentFromModel(a))
		}
	}
	return v
}
