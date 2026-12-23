package service

import (
	"blog-server/common/consts"
	"testing"
)

func TestAIDomainShouldAutoWebSearchAndOverride(t *testing.T) {
	domain := &AIDomainService{}
	tr, fa := true, false

	// 显式 true / false 始终覆盖默认规则。
	if should, explicit := domain.ResolveWebSearchMode(&tr, "继续", consts.AIContextProject); !should || !explicit {
		t.Fatalf("explicit true should force search, got should=%v explicit=%v", should, explicit)
	}
	if should, explicit := domain.ResolveWebSearchMode(&fa, "查一下 Go 1.25 新特性", consts.AIContextGeneral); should || !explicit {
		t.Fatalf("explicit false should disable search, got should=%v explicit=%v", should, explicit)
	}

	cases := []struct {
		name    string
		content string
		mode    string
		want    bool
	}{
		{name: "general substantive question", content: "网络安全法最新修订有哪些变化", mode: consts.AIContextGeneral, want: true},
		{name: "short continuation skipped", content: "继续", mode: consts.AIContextGeneral, want: false},
		{name: "quiz answers skipped", content: "b;abcd;b", mode: consts.AIContextGeneral, want: false},
		{name: "secret bearing skipped", content: "请帮我查 Bearer sk-1234567890abcdef 是什么", mode: consts.AIContextGeneral, want: false},
		{name: "pasted code fence skipped", content: "看下报错\n```go\nfunc main(){}\n```", mode: consts.AIContextGeneral, want: false},
		{name: "project internal code question skipped", content: "解释一下我们项目的 JWT token_version 校验流程", mode: consts.AIContextProject, want: false},
		{name: "project timely law question enabled", content: "查一下数据安全法最新原文和今年修订动态", mode: consts.AIContextProject, want: true},
		{name: "project version lookup enabled", content: "Go 1.25 发布版本有哪些变更", mode: consts.AIContextProject, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, explicit := domain.ResolveWebSearchMode(nil, tc.content, tc.mode)
			if explicit {
				t.Fatalf("nil requested should not be explicit")
			}
			if got != tc.want {
				t.Fatalf("ResolveWebSearchMode(nil, %q, %q) = %v, want %v", tc.content, tc.mode, got, tc.want)
			}
		})
	}
}
