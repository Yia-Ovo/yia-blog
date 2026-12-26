package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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

func TestAIModelChannelFailureDoesNotBypassRequestRefusal(t *testing.T) {
	domain := &AIDomainService{}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"timeout", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}, true},
		{"connection", &repo.AIModelError{Kind: repo.AIModelErrorConnection}, true},
		{"read", &repo.AIModelError{Kind: repo.AIModelErrorResponseRead}, true},
		{"rate_limit", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 429}, true},
		{"service_unavailable", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 503}, true},
		{"upstream_authentication", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401}, true},
		{"ambiguous_http_403_refusal", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403}, false},
		{"wrapped_upstream_authentication", fmt.Errorf("provider: %w", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401}), true},
		{"request_bad", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 400}, false},
		{"not_implemented", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 501}, false},
		{"http_version_unsupported", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 505}, false},
		{"request_invalid", &repo.AIModelError{Kind: repo.AIModelErrorInvalidRequest}, false},
		{"content_refusal", &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse}, false},
		{"content_refusal_with_unrelated_status", &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse, HTTPStatus: 403}, false},
		{"response_limit", &repo.AIModelError{Kind: repo.AIModelErrorResponseLimit}, false},
		{"canceled_provider", &repo.AIModelError{Kind: repo.AIModelErrorCanceled}, false},
		{"canceled_request", context.Canceled, false},
		{"wrapped_canceled_request", fmt.Errorf("request: %w", context.Canceled), false},
		{"website_admin_permission", common.Errno{Code: 403, Msg: "permission denied"}, false},
		{"unknown", errors.New("unknown model error"), false},
		{"nil", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := domain.IsModelChannelFailure(tc.err); got != tc.want {
				t.Fatalf("IsModelChannelFailure=%v, want %v", got, tc.want)
			}
			if got := domain.CanFallbackModelError(tc.err); got != tc.want {
				t.Fatalf("CanFallbackModelError=%v, want %v", got, tc.want)
			}
		})
	}
	if domain.IsRetryableModelError(&repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401}) || domain.IsRetryableModelError(&repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403}) {
		t.Fatal("channel authentication faults must not be relabeled transient quota failures")
	}
}

func TestAIModelAttemptPlanIncludesSolAndBoundsConfiguredKeys(t *testing.T) {
	domain := &AIDomainService{}
	opts := []do.AIModelOption{
		{ID: consts.AIModelDefault}, {ID: consts.AIModelGemini},
		{ID: consts.AIModelCC}, {ID: consts.AIModelSol},
		{ID: consts.AIModelSol}, {ID: "untrusted-model"}, {ID: ""},
	}
	for _, tc := range []struct {
		requested string
		want      []string
	}{
		{consts.AIModelGemini, []string{consts.AIModelGemini, consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault}},
		{consts.AIModelCC, []string{consts.AIModelCC, consts.AIModelSol, consts.AIModelDefault, consts.AIModelGemini}},
		{consts.AIModelSol, []string{consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini}},
		{"", []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelCC, consts.AIModelGemini}},
		{"untrusted-model", []string{consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini}},
	} {
		if got := domain.BuildModelAttemptPlan(tc.requested, opts); !slices.Equal(got, tc.want) {
			t.Fatalf("requested %q: plan=%v, want %v", tc.requested, got, tc.want)
		}
	}
	if got := domain.BuildModelAttemptPlan(consts.AIModelCC, []do.AIModelOption{{ID: consts.AIModelSol}}); !slices.Equal(got, []string{consts.AIModelSol}) {
		t.Fatalf("an unavailable requested channel must retain the configured Sol fallback: %v", got)
	}
	if got := domain.BuildModelAttemptPlan(consts.AIModelSol, []do.AIModelOption{{ID: "unknown"}}); len(got) != 0 {
		t.Fatalf("unknown channels entered a bounded plan: %v", got)
	}
}

func TestAIKeepPrimaryModelFailureOnlyForOpaqueFallback(t *testing.T) {
	domain := &AIDomainService{}
	opaque := errors.New("private unclassified provider diagnostic")
	for _, primary := range []error{
		&repo.AIModelError{Kind: repo.AIModelErrorTimeout},
		&repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 429},
		&repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401},
	} {
		for _, fallback := range []error{opaque, fmt.Errorf("fallback: %w", opaque)} {
			if !domain.KeepPrimaryModelFailure(primary, fallback) {
				t.Fatalf("known primary diagnosis lost to opaque fallback: primary=%T fallback=%T", primary, fallback)
			}
			if domain.CanFallbackModelError(fallback) {
				t.Fatal("opaque feedback preservation must not allow another model attempt")
			}
		}
	}
	primary := &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"explicit_http403", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403}},
		{"explicit_http401", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401}},
		{"explicit_http400", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 400}},
		{"explicit_invalid_request", &repo.AIModelError{Kind: repo.AIModelErrorInvalidRequest}},
		{"explicit_content_refusal", &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse}},
		{"explicit_response_limit", &repo.AIModelError{Kind: repo.AIModelErrorResponseLimit}},
		{"explicit_model_canceled", &repo.AIModelError{Kind: repo.AIModelErrorCanceled}},
		{"explicit_transport_timeout", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}},
		{"explicit_unknown_model_kind", &repo.AIModelError{Kind: "unknown"}},
		{"context_canceled", context.Canceled},
		{"wrapped_context_canceled", fmt.Errorf("fallback: %w", context.Canceled)},
		{"context_deadline", context.DeadlineExceeded},
		{"wrapped_context_deadline", fmt.Errorf("fallback: %w", context.DeadlineExceeded)},
		{"business_permission", common.PermissionErr},
		{"business_parameter_pointer", &common.Errno{Code: 400, Msg: "invalid parameter"}},
		{"wrapped_business_permission", fmt.Errorf("fallback: %w", common.PermissionErr)},
		{"wrapped_business_parameter_pointer", fmt.Errorf("fallback: %w", &common.Errno{Code: 400})},
		{"network_error", &net.DNSError{Err: "synthetic lookup failure"}},
		{"wrapped_network_error", fmt.Errorf("fallback: %w", &net.DNSError{Err: "synthetic lookup failure"})},
		{"io_eof", io.EOF},
		{"io_incomplete", io.ErrUnexpectedEOF},
		{"joined_opaque_and_refusal", errors.Join(opaque, &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse})},
		{"joined_opaque_and_cancellation", errors.Join(opaque, context.Canceled)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if domain.KeepPrimaryModelFailure(primary, tc.err) {
				t.Fatal("an identified fallback result was replaced by the primary diagnosis")
			}
		})
	}
}

func TestAIKeepPrimaryModelFailureDoesNotReplacePrimaryRefusal(t *testing.T) {
	domain := &AIDomainService{}
	opaque := errors.New("unclassified fallback")
	for _, primary := range []error{
		nil, opaque, context.Canceled, common.PermissionErr,
		&repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403},
		&repo.AIModelError{Kind: repo.AIModelErrorInvalidRequest},
		&repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse},
		&repo.AIModelError{Kind: repo.AIModelErrorResponseLimit},
	} {
		if domain.KeepPrimaryModelFailure(primary, opaque) {
			t.Fatalf("a non-fallback primary was selected: %T", primary)
		}
	}
}
