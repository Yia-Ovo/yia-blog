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
	return dto.AIBridgeJob{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, TurnID: j.TurnID, Message: j.Message, Executor: executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt}
}

func AIBridgeToModel(s *do.AIBridgeState) model.AIBridgeModel {
	d := s.Device
	v := model.AIBridgeModel{Version: consts.AIBridgeStateVersion, AdminID: s.AdminID, PairHash: s.PairHash, PairUntil: s.PairUntil, Day: s.Day, Requests: s.Requests, Threads: s.Threads, Jobs: []model.AIBridgeJobModel{}, Device: model.AIBridgeDeviceModel{ID: d.ID, Name: d.Name, TokenHash: d.TokenHash, TokenVersion: d.TokenVersion, CreatedAt: d.CreatedAt, LastSeen: d.LastSeen}}
	for _, j := range s.Jobs {
		v.Jobs = append(v.Jobs, model.AIBridgeJobModel{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, Lease: j.Lease, TurnID: j.TurnID, Message: j.Message, Executor: j.Executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, LeaseUntil: j.LeaseUntil})
	}
	v.PairVersion = s.PairVersion
	return v
}

func AIBridgeFromModel(s model.AIBridgeModel) do.AIBridgeState {
	d := s.Device
	v := do.AIBridgeState{AdminID: s.AdminID, PairHash: s.PairHash, PairUntil: s.PairUntil, Day: s.Day, Requests: s.Requests, Threads: s.Threads, Jobs: []do.AIBridgeJob{}, Device: do.AIBridgeDevice{ID: d.ID, Name: d.Name, TokenHash: d.TokenHash, TokenVersion: d.TokenVersion, CreatedAt: d.CreatedAt, LastSeen: d.LastSeen}}
	if v.Threads == nil {
		v.Threads = map[string]string{}
	}
	v.PairVersion = s.PairVersion
	for _, j := range s.Jobs {
		v.Jobs = append(v.Jobs, do.AIBridgeJob{ID: j.ID, ThreadID: j.ThreadID, Content: j.Content, Status: j.Status, Lease: j.Lease, TurnID: j.TurnID, Message: j.Message, Executor: j.Executor, Answer: j.Answer, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, LeaseUntil: j.LeaseUntil})
	}
	return v
}
