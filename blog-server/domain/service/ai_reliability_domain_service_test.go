package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"slices"
	"testing"
)

func TestAIReliabilityRetryPolicyAndFailoverPlan(t *testing.T) {
	domain := &AIDomainService{}

	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"timeout", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}, true},
		{"connection", &repo.AIModelError{Kind: repo.AIModelErrorConnection}, true},
		{"read_error", &repo.AIModelError{Kind: repo.AIModelErrorResponseRead}, true},
		{"http_504", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 504}, true},
		{"http_429", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 429}, true},
		{"http_403", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403}, false},
		{"invalid_response", &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse}, false},
		{"response_limit", &repo.AIModelError{Kind: repo.AIModelErrorResponseLimit}, false},
		{"deadline", context.DeadlineExceeded, true},
		{"canceled", context.Canceled, false},
	} {
		if got := domain.IsRetryableModelError(tc.err); got != tc.want {
			t.Fatalf("%s: IsRetryableModelError=%v, want %v", tc.name, got, tc.want)
		}
	}

	opts := []do.AIModelOption{
		{ID: consts.AIModelDefault, Name: "Sol", Model: "gpt-6.1-sol"},
		{ID: consts.AIModelCC, Name: "CC", Model: "cc-model"},
		{ID: consts.AIModelGemini, Name: "Neon", Model: "gemini-model"},
	}
	if got := domain.BuildModelAttemptPlan(consts.AIModelGemini, opts); !slices.Equal(got, []string{"gemini", "cc", "default"}) {
		t.Fatalf("unexpected gemini failover plan: %v", got)
	}
	if got := domain.BuildModelAttemptPlan(consts.AIModelCC, opts); !slices.Equal(got, []string{"cc", "default", "gemini"}) {
		t.Fatalf("unexpected cc failover plan: %v", got)
	}
	if got := domain.BuildModelAttemptPlan(consts.AIModelDefault, opts[:1]); !slices.Equal(got, []string{"default"}) {
		t.Fatalf("unexpected single-channel plan: %v", got)
	}
}
