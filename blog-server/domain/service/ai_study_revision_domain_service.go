package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"slices"
)

// AppendTurnAtRevision 以生成回答前的训练版本判断接续顺序，迟到结果只保全历史而不覆盖新进度。
func (s *AIStudyMemoryDomainService) AppendTurnAtRevision(st *do.AIStudyMemory, access do.AIAccess, turn do.AIStudyTurn, expectedRevision uint64) error {
	if err := s.Authorize(st, access); err != nil {
		return err
	}
	if !isValidProjectLinkID(st.OriginLinkID) {
		return common.ParamErr.WithMsg("请先绑定已核验的训练来源。")
	}
	if expectedRevision > st.Revision {
		return studyConflict("回答引用了尚不存在的训练版本，请先同步最新状态。")
	}
	if expectedRevision == st.Revision {
		if err := s.AppendTurn(st, access, turn); err != nil {
			return err
		}
		st.ArchiveOnlyTurns, st.ArchivedOnly = nil, false
		return nil
	}
	if !validStudyTurn(turn) {
		return common.ParamErr.WithMsg("训练问答无效或超出保存上限。")
	}
	for _, old := range st.RecentTurns {
		if old.RequestID == turn.RequestID {
			if old.ConversationID != turn.ConversationID || old.Question != turn.Question || old.Answer != turn.Answer {
				return studyConflict("重复训练问答的内容不同。")
			}
			st.ArchivedOnly = true
			return nil
		}
	}
	for _, old := range st.ArchiveOnlyTurns {
		if old.RequestID == turn.RequestID {
			if old.ConversationID != turn.ConversationID || old.Question != turn.Question || old.Answer != turn.Answer {
				return studyConflict("重复迟到问答的内容不同。")
			}
			st.ArchivedOnly = true
			return nil
		}
	}
	if len(st.ArchiveOnlyTurns) >= AIStudyRecentMaxTurns {
		return common.ParamErr.WithMsg("单次迟到问答归档数量超出上限。")
	}
	turn.CompletedAt = turn.CompletedAt.UTC()
	st.ArchiveOnlyTurns = append(slices.Clone(st.ArchiveOnlyTurns), turn)
	st.ArchivedOnly = true
	return nil
}
