package repo

import (
	domainrepo "blog-server/domain/repo"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAIProvidersClassifyOnlyExplicitUnavailableModelCodes(t *testing.T) {
	for _, status := range []int{400, 404} {
		for _, code := range []string{"model_not_found", "unrecognized_model", "model_unavailable"} {
			t.Run(fmt.Sprintf("%d-%s", status, code), func(t *testing.T) {
				body := fmt.Sprintf(`{"error":{"code":%q,"type":"invalid_request_error","message":%q}}`, code, aiDiagnosticSecret)
				transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
				})
				for _, provider := range aiDiagnosticProviders("https://fixture.invalid", transport, 0) {
					answer, err := provider.repo.Reply(context.Background(), "question", nil)
					assertAIModelDiagnostic(t, answer, err, domainrepo.AIModelErrorModelUnavailable, 0)
				}
			})
		}
	}
	for _, sample := range []struct {
		status int
		body   string
	}{
		{400, `{"error":{"code":"invalid_request_error","message":"model_not_found"}}`},
		{404, `{"error":{"code":"not_found","message":"unrecognized_model"}}`},
		{400, `{"error":{"type":"content_filter","code":"model_not_found"}}`},
		{403, `{"error":{"code":"model_not_found"}}`},
		{400, `{"error":{"message":"model not found"}}`},
	} {
		transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: sample.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(sample.body))}, nil
		})
		for _, provider := range aiDiagnosticProviders("https://fixture.invalid", transport, 0) {
			answer, err := provider.repo.Reply(context.Background(), "question", nil)
			assertAIModelDiagnostic(t, answer, err, domainrepo.AIModelErrorHTTP, sample.status)
		}
	}
}

type modelDiagnosticCountingReader struct {
	reader io.Reader
	read   int
}

func (r *modelDiagnosticCountingReader) Read(data []byte) (int, error) {
	n, err := r.reader.Read(data)
	r.read += n
	return n, err
}

func TestAIModelUnavailableHTTPReadIsBoundedAnd403BodyIsNotRead(t *testing.T) {
	for _, status := range []int{400, 404, 403} {
		reader := &modelDiagnosticCountingReader{reader: strings.NewReader(strings.Repeat(" ", aiModelDiagnosticMaxBytes) + `{"error":{"code":"model_not_found"}}`)}
		err := aiModelHTTPResponseFailure(&http.Response{StatusCode: status, Body: io.NopCloser(reader)})
		if err.Kind != domainrepo.AIModelErrorHTTP || reader.read > aiModelDiagnosticMaxBytes || (status == 403 && reader.read != 0) {
			t.Fatal("unbounded error read or refusal reclassified")
		}
	}
}

func TestAIProvidersClassifyStructuredUnavailableWithoutPublishingErrorBody(t *testing.T) {
	for _, stream := range []bool{false, true} {
		body := `{"type":"error","error":{"type":"unrecognized_model","message":"` + aiDiagnosticSecret + `"}}`
		contentType := "application/json"
		if stream {
			contentType = "text/event-stream"
			body = "data: " + body + "\n\n"
		}
		transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		for _, provider := range aiDiagnosticProviders("https://fixture.invalid", transport, 0) {
			deltas := 0
			answer, err := provider.repo.(domainrepo.AIStreamingModelRepo).ReplyStream(context.Background(), "question", nil, func(string) { deltas++ })
			assertAIModelDiagnostic(t, answer, err, domainrepo.AIModelErrorModelUnavailable, 0)
			if deltas != 0 {
				t.Fatal("error body was published as model answer")
			}
		}
	}
}
