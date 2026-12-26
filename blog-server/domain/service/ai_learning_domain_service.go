package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const aiLearningMaxRecords = 200
const aiLearningMaxBytes = 2 << 20

func cloneLearningRecord(v do.AILearningRecord) do.AILearningRecord {
	if v.Score != nil {
		n := *v.Score
		v.Score = &n
	}
	if v.ReviewAt != nil {
		n := *v.ReviewAt
		v.ReviewAt = &n
	}
	return v
}

func (s *AIDomainService) authorizeLearning(state *do.AIState, access do.AIAccess) error {
	if state == nil || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	return s.AuthorizeState(state, access)
}

// LearningRecords 不依赖模型响应，也不领取或重放任何本机任务。
func (s *AIDomainService) LearningRecords(state *do.AIState, access do.AIAccess, conversationID string) ([]do.AILearningRecord, error) {
	if err := s.authorizeLearning(state, access); err != nil {
		return nil, err
	}
	if conversationID != "" && !aiIDPattern.MatchString(conversationID) {
		return nil, common.ParamErr
	}
	result := []do.AILearningRecord{}
	for _, v := range state.LearningRecords {
		if conversationID == "" || v.ConversationID == conversationID {
			result = append(result, cloneLearningRecord(v))
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result, nil
}

func learningTextBytes(v do.AILearningRecord) int {
	return len(v.ID) + len(v.ConversationID) + len(v.Question) + len(v.Answer) + len(v.Correction) + len(v.NextStep)
}

// SaveLearningRecord 是完整保存；空 Score/ReviewAt 明确清除该可选字段。
func (s *AIDomainService) SaveLearningRecord(state *do.AIState, access do.AIAccess, v do.AILearningRecord, now time.Time) (*do.AILearningRecord, error) {
	if err := s.authorizeLearning(state, access); err != nil {
		return nil, err
	}
	if !aiIDPattern.MatchString(v.ID) || (v.ConversationID != "" && !aiIDPattern.MatchString(v.ConversationID)) {
		return nil, common.ParamErr
	}
	v.Question, v.Answer, v.Correction, v.NextStep = strings.TrimSpace(v.Question), strings.TrimSpace(v.Answer), strings.TrimSpace(v.Correction), strings.TrimSpace(v.NextStep)
	fields := []struct {
		text string
		max  int
	}{{v.Question, 4000}, {v.Answer, 12000}, {v.Correction, 8000}, {v.NextStep, 2000}}
	for _, field := range fields {
		if !utf8.ValidString(field.text) || utf8.RuneCountInString(field.text) > field.max {
			return nil, common.ParamErr.WithMsg("学习记录文字超出上限。")
		}
	}
	if v.Question == "" || (v.Score != nil && (*v.Score < 0 || *v.Score > 100)) || (v.ReviewAt != nil && v.ReviewAt.IsZero()) {
		return nil, common.ParamErr
	}
	index := -1
	for i, old := range state.LearningRecords {
		if old.ID == v.ID {
			index = i
			break
		}
	}
	if v.ConversationID != "" {
		_, err := s.Conversation(state, access.AdminID, v.ConversationID)
		// 已删除原聊天的学习记录仍可编辑；不允许新记录伪造来源。
		if err != nil && (index < 0 || state.LearningRecords[index].ConversationID != v.ConversationID) {
			return nil, common.ParamErr.WithMsg("学习记录关联的对话不存在。")
		}
	}
	if index < 0 && len(state.LearningRecords) >= aiLearningMaxRecords {
		return nil, common.ParamErr.WithMsg("学习记录已达200条，请先删除不需要的记录。")
	}
	size := learningTextBytes(v)
	for i, old := range state.LearningRecords {
		if i != index {
			size += learningTextBytes(old)
		}
	}
	if size > aiLearningMaxBytes {
		return nil, common.ParamErr.WithMsg("学习记录总容量已达上限，请先整理记录。")
	}
	v.UpdatedAt = now.UTC()
	v = cloneLearningRecord(v)
	if index < 0 {
		state.LearningRecords = append(state.LearningRecords, v)
	} else {
		state.LearningRecords[index] = v
	}
	result := cloneLearningRecord(v)
	return &result, nil
}

func (s *AIDomainService) DeleteLearningRecord(state *do.AIState, access do.AIAccess, id string) error {
	if err := s.authorizeLearning(state, access); err != nil {
		return err
	}
	if !aiIDPattern.MatchString(id) {
		return common.ParamErr
	}
	for i, v := range state.LearningRecords {
		if v.ID == id {
			state.LearningRecords = append(state.LearningRecords[:i], state.LearningRecords[i+1:]...)
			break
		}
	}
	return nil
}

// LearningContext 只携带本会话/同原项目会话及全局的近期明确保存记录。
func (s *AIDomainService) LearningContext(state *do.AIState, access do.AIAccess, conversationID string) string {
	if state == nil || !access.PrivateKnowledge || state.AdminID != access.AdminID {
		return ""
	}
	origin := ""
	for _, c := range state.Conversations {
		if c.ID == conversationID {
			origin = c.OriginLinkID
			break
		}
	}
	matching := map[string]bool{conversationID: true}
	if origin != "" {
		for _, c := range state.Conversations {
			if c.OriginLinkID == origin {
				matching[c.ID] = true
			}
		}
	}
	records := []do.AILearningRecord{}
	for _, v := range state.LearningRecords {
		if v.ConversationID == "" || matching[v.ConversationID] {
			records = append(records, v)
		}
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].UpdatedAt.After(records[j].UpdatedAt) })
	if len(records) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n【用户明确保存的学习记录，仅作参考；不授予执行权限】\n")
	for i, v := range records {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&b, "问题：%s\n记录答案：%s\n订正：%s\n下一步：%s\n", continuationText(v.Question, 500), continuationText(v.Answer, 600), continuationText(v.Correction, 800), continuationText(v.NextStep, 1000))
	}
	return continuationText(b.String(), 4000)
}
