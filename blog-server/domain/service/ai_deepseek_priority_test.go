package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"slices"
	"testing"
)

func TestDeepSeekRemainsLastFallbackUnlessExplicitlySelected(t *testing.T) {
	domain := &AIDomainService{}
	// 配置列表即使先列 DeepSeek，也不能改变现有通道的故障切换顺序。
	options := []do.AIModelOption{
		{ID: "deepseek", Name: "DeepSeek Flash", Model: "deepseek-flash"},
		{ID: consts.AIModelGemini}, {ID: consts.AIModelCC},
		{ID: consts.AIModelDefault}, {ID: consts.AIModelSol},
	}
	for _, sample := range []struct {
		requested string
		want      []string
	}{
		{"", []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelCC, consts.AIModelGemini, "deepseek"}},
		{consts.AIModelDefault, []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelCC, consts.AIModelGemini, "deepseek"}},
		{consts.AIModelSol, []string{consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini, "deepseek"}},
		{consts.AIModelCC, []string{consts.AIModelCC, consts.AIModelSol, consts.AIModelDefault, consts.AIModelGemini, "deepseek"}},
		{consts.AIModelGemini, []string{consts.AIModelGemini, consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, "deepseek"}},
		{"deepseek", []string{"deepseek", consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini}},
	} {
		t.Run(sample.requested, func(t *testing.T) {
			if got := domain.BuildModelAttemptPlan(sample.requested, options); !slices.Equal(got, sample.want) {
				t.Fatalf("model priority=%v, want %v", got, sample.want)
			}
		})
	}
}
