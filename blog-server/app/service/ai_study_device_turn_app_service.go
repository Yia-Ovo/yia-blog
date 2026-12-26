package service

import (
	"blog-server/domain/do"
	"context"
	"time"
)

// AIStudyTurnCommand 是设备完成回合的来源记录，不用于恢复云端聊天或执行原生任务。
type AIStudyTurnCommand struct {
	ExpectedRevision                                                   uint64
	OriginLinkID, StudyID, RequestID, ConversationID, Question, Answer string
}

// DeviceStudyTurn 复核配对凭据和项目来源后，只追加真实已完成训练问答。
func (s *AIAppService) DeviceStudyTurn(ctx context.Context, token string, cmd AIStudyTurnCommand) (*do.AIStudyMemory, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	source, err := s.deviceStudySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	lease, err := s.acquireStudy(access.AdminID, source.StudyID)
	if err != nil {
		return nil, err
	}
	defer s.releaseStudy(lease)
	turn := do.AIStudyTurn{RequestID: cmd.RequestID, ConversationID: cmd.ConversationID, Question: cmd.Question, Answer: cmd.Answer, CompletedAt: time.Now().UTC()}
	var archivedOnly bool
	err = s.studyMemory.Update(ctx, access.AdminID, source.StudyID, func(st *do.AIStudyMemory) error {
		previousOrigin, previousRevision := st.OriginLinkID, st.Revision
		st.OriginLinkID = cmd.OriginLinkID
		if err := s.studyDomain.AppendTurnAtRevision(st, access, turn, cmd.ExpectedRevision); err != nil {
			return err
		}
		archivedOnly = st.ArchivedOnly
		if st.Revision == previousRevision {
			st.OriginLinkID = previousOrigin
		}
		return nil
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	result, err := s.deviceStudySource(ctx, access, cmd.OriginLinkID, source.StudyID)
	if err != nil {
		return nil, err
	}
	result.ArchivedOnly = archivedOnly
	return result, nil
}
