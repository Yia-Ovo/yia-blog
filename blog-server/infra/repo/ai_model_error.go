package repo

import (
	domainrepo "blog-server/domain/repo"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
)

const aiModelResponseMaxBytes = 4 << 20
const aiModelDiagnosticMaxBytes = 16 << 10

func aiModelFailure(kind string) *domainrepo.AIModelError {
	return &domainrepo.AIModelError{Kind: kind}
}

func aiModelHTTPFailure(status int) *domainrepo.AIModelError {
	if status < 100 || status > 599 {
		status = 0
	}
	return &domainrepo.AIModelError{Kind: domainrepo.AIModelErrorHTTP, HTTPStatus: status}
}

// aiModelHTTPResponseFailure 只在400/404内读取有界结构化错误，不回传上游正文或绕过403拒绝。
func aiModelHTTPResponseFailure(response *http.Response) *domainrepo.AIModelError {
	if response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusNotFound {
		var raw json.RawMessage
		if json.NewDecoder(io.LimitReader(response.Body, aiModelDiagnosticMaxBytes)).Decode(&raw) == nil {
			if unavailable := aiModelUnavailableFailure(raw); unavailable != nil {
				return unavailable
			}
		}
	}
	return aiModelHTTPFailure(response.StatusCode)
}

// aiModelUnavailableFailure 仅接受明确错误码，不从message中的词、普通not_found或模型正文推断。
func aiModelUnavailableFailure(raw []byte) *domainrepo.AIModelError {
	if len(raw) == 0 || len(raw) > aiModelDiagnosticMaxBytes || !aiModelUnavailableCode(raw, 0) {
		return nil
	}
	return aiModelFailure(domainrepo.AIModelErrorModelUnavailable)
}

func aiModelUnavailableCode(raw []byte, depth int) bool {
	if depth > 2 {
		return false
	}
	var fields struct {
		Code     json.RawMessage `json:"code"`
		Type     json.RawMessage `json:"type"`
		Error    json.RawMessage `json:"error"`
		Response json.RawMessage `json:"response"`
	}
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	var kind, code string
	_ = json.Unmarshal(fields.Type, &kind)
	_ = json.Unmarshal(fields.Code, &code)
	switch kind {
	case "refusal", "content_filter", "content_policy_violation", "safety":
		return false
	}
	for _, value := range []string{code, kind} {
		switch value {
		case "model_not_found", "unrecognized_model", "model_unavailable":
			return true
		}
	}
	return (len(fields.Error) > 0 && aiModelUnavailableCode(fields.Error, depth+1)) || (len(fields.Response) > 0 && aiModelUnavailableCode(fields.Response, depth+1))
}

func aiModelStructuredFailure(raw []byte) *domainrepo.AIModelError {
	if unavailable := aiModelUnavailableFailure(raw); unavailable != nil {
		return unavailable
	}
	return aiModelFailure(domainrepo.AIModelErrorInvalidResponse)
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
