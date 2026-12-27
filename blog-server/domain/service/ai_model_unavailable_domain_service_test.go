package service

import (
	"blog-server/domain/repo"
	"testing"
)

func TestAIUnavailableModelIsChannelFailureWithoutSameChannelRetry(t *testing.T) {
	domain := &AIDomainService{}
	err := &repo.AIModelError{Kind: repo.AIModelErrorModelUnavailable}
	if !domain.IsModelChannelFailure(err) || !domain.CanFallbackModelError(err) || domain.IsRetryableModelError(err) {
		t.Fatal("known unavailable model did not permit fallback or became a same-channel transient retry")
	}
	if err.Error() != "AI model model_unavailable" {
		t.Fatal("unavailable diagnosis did not remain fixed and safe")
	}
}
