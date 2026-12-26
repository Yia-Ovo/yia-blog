package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
)

// StudyKnowledgeQuery 让已明确的公考资料聊天短口令继续检索备考接续点，通用聊天保持原查询。
func (s *AIDomainService) StudyKnowledgeQuery(content string, conversation do.AIConversation) string {
	if conversation.ContextMode != consts.AIContextProject {
		return content
	}
	texts := []string{content, conversation.Title, conversation.OriginLinkContext}
	// 来源标题可在接力时改变，近期已完成问答仍是接续依据；不由未完成回答决定主题。
	for i, seen := len(conversation.Messages)-1, 0; i >= 0 && seen < 14; i-- {
		message := conversation.Messages[i]
		if message.Status == consts.AIStatusCompleted {
			texts = append(texts, message.Content)
			seen++
		}
	}
	for _, text := range texts {
		if hasExamContext(text) {
			return "公考备考 当前接续点 " + content
		}
	}
	return content
}

func hasExamContext(text string) bool {
	for _, term := range []string{"公考", "公务训练", "备考", "广西公安", "专业科目笔试"} {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}
