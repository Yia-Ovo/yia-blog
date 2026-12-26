package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"slices"
	"strings"
	"time"
)

func studyTurnCheckpoint(turn do.AIStudyTurn) string {
	return "【最近已完成问答接续参考；不是新的用户问题，完整原文已归档】\n问题：" + continuationText(turn.Question, 3000) + "\n回答：" + continuationText(turn.Answer, 8500)
}

// ValidStudyConversationID 接受云端聊天 ID 或受限原生会话 ID；原生来源不冒充云端会话身份。
func ValidStudyConversationID(id string) bool {
	return aiIDPattern.MatchString(id) || isValidNativeSessionID(id)
}

func validStudyTurn(turn do.AIStudyTurn) bool {
	return aiIDPattern.MatchString(turn.RequestID) && ValidStudyConversationID(turn.ConversationID) && !turn.CompletedAt.IsZero() && strings.TrimSpace(turn.Question) != "" && strings.TrimSpace(turn.Answer) != "" && studyTextValid(turn.Question, 4000) && studyTextValid(turn.Answer, 12000)
}

// SaveCheckpoint 在同一次保存中带入已核对的完整问答，初始化训练时不丢失接续上下文。
func (s *AIStudyMemoryDomainService) SaveCheckpoint(st *do.AIStudyMemory, access do.AIAccess, requestID string, expectedRevision uint64, summary, progress, pending, archive string, turns []do.AIStudyTurn, now time.Time) (*do.AIStudyMemory, error) {
	if err := s.Authorize(st, access); err != nil {
		return nil, err
	}
	if st.LastSaveRequestID == requestID {
		return s.Save(st, access, requestID, expectedRevision, summary, progress, pending, archive, now)
	}
	if len(turns) > AIStudyRecentMaxTurns {
		return nil, common.ParamErr.WithMsg("训练检查点最多携带七组近期完整问答。")
	}
	candidate := *st
	candidate.RecentTurns = slices.Clone(st.RecentTurns)
	seen := map[string]bool{}
	for _, turn := range turns {
		if !validStudyTurn(turn) || seen[turn.RequestID] {
			return nil, common.ParamErr.WithMsg("训练检查点问答无效。")
		}
		seen[turn.RequestID] = true
		matched := false
		for _, old := range candidate.RecentTurns {
			if old.RequestID == turn.RequestID {
				if old.ConversationID != turn.ConversationID || old.Question != turn.Question || old.Answer != turn.Answer {
					return nil, studyConflict("训练检查点不能改写已有问答。")
				}
				matched = true
				break
			}
		}
		if !matched {
			turn.CompletedAt = turn.CompletedAt.UTC()
			candidate.RecentTurns = append(candidate.RecentTurns, turn)
		}
	}
	if len(candidate.RecentTurns) > AIStudyRecentMaxTurns {
		candidate.RecentTurns = slices.Clone(candidate.RecentTurns[len(candidate.RecentTurns)-AIStudyRecentMaxTurns:])
	}
	if _, err := s.Save(&candidate, access, requestID, expectedRevision, summary, progress, pending, archive, now); err != nil {
		return nil, err
	}
	if strings.TrimSpace(pending) == "" && len(candidate.RecentTurns) > 0 {
		candidate.PendingQuestion = studyTurnCheckpoint(candidate.RecentTurns[len(candidate.RecentTurns)-1])
	}
	*st = candidate
	return studyMemoryClone(st), nil
}
