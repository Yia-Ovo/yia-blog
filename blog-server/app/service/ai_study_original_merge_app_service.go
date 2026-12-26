package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type aiStudyOriginalPair struct {
	turn    do.AIStudyTurn
	clipped bool
}

func aiStudyOriginalRequest(message do.AIMessage) (string, bool) {
	if message.RequestID != "" {
		return message.RequestID, false
	}
	suffix := "-u"
	if message.Role == consts.AIRoleAssistant {
		suffix = "-a"
	}
	if strings.HasPrefix(message.ID, "link-") && strings.HasSuffix(message.ID, suffix) {
		return strings.TrimSuffix(strings.TrimPrefix(message.ID, "link-"), suffix), true
	}
	return "", false
}

// aiStudyConversationOriginals 只读完整已完成问答，保留原文，不限制为仓储的七组快照。
func aiStudyConversationOriginals(c do.AIConversation, excluded string) []aiStudyOriginalPair {
	questions := map[string]do.AIMessage{}
	for _, message := range c.Messages {
		id, _ := aiStudyOriginalRequest(message)
		if id != "" && id != excluded && message.Role == consts.AIRoleUser && message.Status == consts.AIStatusCompleted && !safelyIsStudyCommand(message) {
			questions[id] = message
		}
	}
	result := []aiStudyOriginalPair{}
	for _, message := range c.Messages {
		id, seed := aiStudyOriginalRequest(message)
		question, found := questions[id]
		if !found || message.Role != consts.AIRoleAssistant || message.Status != consts.AIStatusCompleted {
			continue
		}
		clipped := seed && (strings.Contains(question.Content, "…（已截取，原记录仍保留）") || strings.Contains(message.Content, "…（已截取，原记录仍保留）"))
		result = append(result, aiStudyOriginalPair{turn: do.AIStudyTurn{RequestID: id, ConversationID: c.ID, Question: question.Content, Answer: message.Content, CompletedAt: message.CreateAt}, clipped: clipped})
	}
	return result
}

// studyOriginalContext 合并已保存 Study 和当前会话原文，旧 seed 仅从真实来源重读，不改写旧会话。
func (s *AIAppService) studyOriginalContext(ctx context.Context, access do.AIAccess, saved *do.AIStudyMemory, c do.AIConversation, excluded string) (string, error) {
	pairs := aiStudyConversationOriginals(c, excluded)
	unique := []aiStudyOriginalPair{}
	positions := map[string]int{}
	for _, pair := range pairs {
		if index, found := positions[pair.turn.RequestID]; found {
			unique[index] = pair
		} else {
			positions[pair.turn.RequestID] = len(unique)
			unique = append(unique, pair)
		}
	}
	pairs = unique
	ids := []string{}
	for _, pair := range pairs {
		if pair.clipped {
			ids = append(ids, pair.turn.RequestID)
		}
	}
	if len(ids) > 0 && s.projectLinks != nil && s.projectLinkDomain != nil {
		current, _, err := s.projectLinkDomain.AuthorizeOwner(ctx, access.AdminID)
		if err != nil {
			return "", err
		}
		var source *do.AIProjectLinkContinuation
		err = s.projectLinks.Update(ctx, access.AdminID, func(state *do.ProjectLinkState) error {
			var e error
			source, e = s.projectLinkDomain.BuildProjectLinkContinuation(state, current, c.OriginLinkID, time.Now(), ids)
			if e != nil {
				return e
			}
			return errStudyReadOnly
		})
		if errno, ok := err.(common.Errno); ok && errno.Code == common.PermissionErr.Code {
			return "", errno
		}
		if errors.Is(err, errStudyReadOnly) && source != nil {
			probe := &do.AIState{AdminID: access.AdminID, PrivateKnowledge: true, Conversations: []do.AIConversation{c}}
			if s.domain.SeedProjectLinkConversation(probe, access, c.ID, source) == nil {
				original := do.AIConversation{ID: c.ID, Messages: source.Messages}
				for _, recovered := range aiStudyConversationOriginals(original, excluded) {
					for i := range pairs {
						if pairs[i].turn.RequestID == recovered.turn.RequestID {
							pairs[i] = recovered
							break
						}
					}
				}
			}
		}
	}
	copy := *saved
	for _, turn := range saved.RecentTurns {
		if turn.RequestID == excluded {
			continue
		}
		if index, found := positions[turn.RequestID]; found {
			pairs[index] = aiStudyOriginalPair{turn: turn}
		} else {
			positions[turn.RequestID] = len(pairs)
			pairs = append(pairs, aiStudyOriginalPair{turn: turn})
		}
	}
	copy.RecentTurns = []do.AIStudyTurn{}
	missing := 0
	for _, pair := range pairs {
		if pair.clipped {
			missing++
			continue
		}
		copy.RecentTurns = append(copy.RecentTurns, pair.turn)
	}
	sort.SliceStable(copy.RecentTurns, func(i, j int) bool { return copy.RecentTurns[i].CompletedAt.Before(copy.RecentTurns[j].CompletedAt) })
	prefix := fmt.Sprintf("来源集合：已保存Study与当前会话已完成问答，按请求ID去重，Study原文优先。旧来源带截取标记且未能补全的%d组未装载；没有据摘要重建。\n", missing)
	return prefix + aiStudyOriginalContext(&copy, aiStudyOriginalContextMaxRunes-utf8.RuneCountInString(prefix)), nil
}
