package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
)

func TestStudyKnowledgeQueryKeepsExamContinuationAndGeneralIsolation(t *testing.T) {
	s := &AIDomainService{}
	for _, tc := range []struct {
		name, content, title, mode, want string
	}{
		{"exam short continuation", "继续", "公务训练", consts.AIContextProject, "公考备考 当前接续点 继续"},
		{"explicit exam", "接续公考", "新对话", consts.AIContextProject, "公考备考 当前接续点 接续公考"},
		{"exam title", "出题", "广西公安备考", consts.AIContextProject, "公考备考 当前接续点 出题"},
		{"general conversation", "接续公考", "公务训练", consts.AIContextGeneral, "接续公考"},
		{"engineering conversation", "继续", "项目开发", consts.AIContextProject, "继续"},
		{"technical interview", "Go面试", "模拟面试", consts.AIContextProject, "Go面试"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := s.StudyKnowledgeQuery(tc.content, do.AIConversation{Title: tc.title, ContextMode: tc.mode})
			if got != tc.want {
				t.Fatalf("query = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStudyKnowledgeQueryUsesSavedSourceAndCompletedHistory(t *testing.T) {
	s := &AIDomainService{}
	for _, tc := range []struct {
		name         string
		conversation do.AIConversation
		want         string
	}{
		{"saved source", do.AIConversation{ContextMode: consts.AIContextProject, Title: "工作区 · 云端接续", OriginLinkContext: "历史用户决定：广西公安备考"}, "公考备考 当前接续点 继续"},
		{"completed training", do.AIConversation{ContextMode: consts.AIContextProject, Title: "工作区 · 云端接续", Messages: []do.AIMessage{{Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, Content: "公考训练已批改至164题"}}}, "公考备考 当前接续点 继续"},
		{"pending is not history", do.AIConversation{ContextMode: consts.AIContextProject, Title: "项目开发", Messages: []do.AIMessage{{Role: consts.AIRoleAssistant, Status: consts.AIStatusPending, Content: "公考训练"}}}, "继续"},
		{"general stays isolated", do.AIConversation{ContextMode: consts.AIContextGeneral, OriginLinkContext: "公考训练"}, "继续"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.StudyKnowledgeQuery("继续", tc.conversation); got != tc.want {
				t.Fatalf("query = %q, want %q", got, tc.want)
			}
		})
	}
}
