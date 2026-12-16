package repo

import (
	domainrepo "blog-server/domain/repo"
	"bufio"
	"context"
	"errors"
	"io"
	"net"
)

const aiModelResponseMaxBytes = 4 << 20

func aiModelFailure(kind string) *domainrepo.AIModelError {
	return &domainrepo.AIModelError{Kind: kind}
}

func aiModelHTTPFailure(status int) *domainrepo.AIModelError {
	if status < 100 || status > 599 {
		status = 0
	}
	return &domainrepo.AIModelError{Kind: domainrepo.AIModelErrorHTTP, HTTPStatus: status}
}

func aiModelTransportFailure(ctx context.Context, err error) *domainrepo.AIModelError {
	return aiModelIOFailure(ctx, err, domainrepo.AIModelErrorConnection)
}

func aiModelReadFailure(ctx context.Context, err error) *domainrepo.AIModelError {
	if errors.Is(err, bufio.ErrTooLong) {
		return aiModelFailure(domainrepo.AIModelErrorResponseLimit)
	}
	return aiModelIOFailure(ctx, err, domainrepo.AIModelErrorResponseRead)
}

func aiModelIOFailure(ctx context.Context, err error, fallback string) *domainrepo.AIModelError {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return aiModelFailure(domainrepo.AIModelErrorTimeout)
	}
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return aiModelFailure(domainrepo.AIModelErrorCanceled)
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return aiModelFailure(domainrepo.AIModelErrorTimeout)
	}
	return aiModelFailure(fallback)
}

func readAIModelResponse(ctx context.Context, reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, aiModelResponseMaxBytes+1))
	if err != nil {
		return nil, aiModelReadFailure(ctx, err)
	}
	if len(data) > aiModelResponseMaxBytes {
		return nil, aiModelFailure(domainrepo.AIModelErrorResponseLimit)
	}
	return data, nil
}
