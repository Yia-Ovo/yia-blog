package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"encoding/json"
	"strings"
)

func studyConversationTurns(c do.AIConversation, excluded string) []do.AIStudyTurn {
	questions := map[string]do.AIMessage{}
	for _, m := range c.Messages {
		if m.Role == consts.AIRoleUser && m.Status == consts.AIStatusCompleted && m.RequestID != "" && m.RequestID != excluded && !safelyIsStudyCommand(m) {
			questions[m.RequestID] = m
		}
	}
	turns := []do.AIStudyTurn{}
	for _, m := range c.Messages {
		q, ok := questions[m.RequestID]
		if !ok || m.Role != consts.AIRoleAssistant || m.Status != consts.AIStatusCompleted {
			continue
		}
		question := q.Content
		if strings.TrimSpace(question) == "" {
			names := []string{}
			for _, a := range q.Attachments {
				names = append(names, a.Name)
			}
			question = "用户提交附件：" + strings.Join(names, "、")
		}
		turns = append(turns, do.AIStudyTurn{RequestID: m.RequestID, ConversationID: c.ID, Question: question, Answer: m.Content, CompletedAt: c.UpdateAt})
	}
	if len(turns) > 7 {
		turns = turns[len(turns)-7:]
	}
	return turns
}

func safelyIsStudyCommand(m do.AIMessage) bool {
	return domainservice.NewAIStudyMemoryDomainService().IsMemoryCommand(m.Content, len(m.Attachments) != 0)
}

// persistStudyTurn 在 AIState 完成写入后调用；任何模型都维护同一份项目训练记忆。
func (s *AIAppService) persistStudyTurn(ctx context.Context, cmd AISendCommand, c do.AIConversation) error {
	if s.studyMemory == nil || c.ContextMode != consts.AIContextProject || c.OriginLinkID == "" || c.StudyID == "" {
		return nil
	}
	access, err := s.access(ctx, cmd.AdminID)
	if err != nil {
		return err
	}
	study, err := s.studySource(ctx, access, c.OriginLinkID, c.StudyID)
	if err != nil {
		return err
	}
	turns := studyConversationTurns(c, "")
	var current *do.AIStudyTurn
	for i := range turns {
		if turns[i].RequestID == cmd.RequestID {
			current = &turns[i]
			break
		}
	}
	if current == nil {
		return nil
	}
	if study.Revision == 0 {
		archive, err := json.Marshal(struct {
			Source         string         `json:"source"`
			StudyID        string         `json:"study_id"`
			ConversationID string         `json:"conversation_id"`
			Messages       []do.AIMessage `json:"messages"`
		}{"server-completed-conversation", study.StudyID, c.ID, completedStudyMessages(c, "")})
		if err != nil {
			return err
		}
		_, err = s.saveStudy(ctx, access, AIStudySaveCommand{StudyID: study.StudyID, OriginLinkID: c.OriginLinkID, RequestID: cmd.RequestID, ExpectedRevision: 0, Summary: study.Summary, Progress: study.Progress, PendingQuestion: study.PendingQuestion, Archive: string(archive)}, turns)
		return err
	}
	err = s.studyMemory.Update(ctx, access.AdminID, study.StudyID, func(st *do.AIStudyMemory) error {
		previousOrigin, previousRevision := st.OriginLinkID, st.Revision
		st.OriginLinkID = c.OriginLinkID
		err := s.studyDomain.AppendTurn(st, access, *current)
		if err == nil && st.Revision == previousRevision {
			st.OriginLinkID = previousOrigin
		}
		return err
	})
	return aiStorageError(err)
}
