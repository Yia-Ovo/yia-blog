package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const aiDiagnosticSecret = "private-key-body-url-cause"

type aiDiagnosticRoundTripper func(*http.Request) (*http.Response, error)

func (f aiDiagnosticRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type aiDiagnosticTimeout struct{}

func (aiDiagnosticTimeout) Error() string   { return aiDiagnosticSecret }
func (aiDiagnosticTimeout) Timeout() bool   { return true }
func (aiDiagnosticTimeout) Temporary() bool { return false }

type aiDiagnosticReadError struct {
	io.Reader
	err error
}

func (r aiDiagnosticReadError) Read(data []byte) (int, error) {
	n, err := r.Reader.Read(data)
	if err == io.EOF {
		return n, r.err
	}
	return n, err
}

func aiDiagnosticProviders(base string, transport http.RoundTripper, timeout time.Duration) []struct {
	name string
	repo domainrepo.AIModelRepo
} {
	responses := NewAIResponsesRepo(base, aiDiagnosticSecret, "model")
	chat := NewAIChatCompletionsRepo(base, aiDiagnosticSecret, "model")
	gemini := NewAIGeminiRepo(base, aiDiagnosticSecret, "model")
	anthropic := NewAIAnthropicRepo(base, aiDiagnosticSecret, "model")
	for _, client := range []*http.Client{responses.client, chat.client, gemini.client, anthropic.client} {
		client.Transport = transport
		if timeout != 0 {
			client.Timeout = timeout
		}
	}
	return []struct {
		name string
		repo domainrepo.AIModelRepo
	}{{"responses", responses}, {"chat", chat}, {"gemini", gemini}, {"anthropic", anthropic}}
}

func assertAIModelDiagnostic(t *testing.T, answer string, err error, kind string, status int) {
	t.Helper()
	var diagnostic *domainrepo.AIModelError
	if answer != "" || !errors.As(err, &diagnostic) {
		t.Fatalf("expected empty answer and typed failure, got %q %v", answer, err)
	}
	if diagnostic.Kind != kind || diagnostic.HTTPStatus != status {
		t.Fatalf("wrong diagnostic: %+v", diagnostic)
	}
	if strings.Contains(err.Error(), aiDiagnosticSecret) || errors.Unwrap(err) != nil {
		t.Fatalf("sensitive cause retained: %v", err)
	}
}

func TestAIModelErrorTextIsBounded(t *testing.T) {
	for _, sample := range []struct {
		kind   string
		status int
		text   string
	}{
		{domainrepo.AIModelErrorTimeout, 503, "AI model timeout"},
		{domainrepo.AIModelErrorCanceled, 0, "AI model canceled"},
		{domainrepo.AIModelErrorConnection, 0, "AI model connection"},
		{domainrepo.AIModelErrorInvalidRequest, 0, "AI model invalid_request"},
		{domainrepo.AIModelErrorResponseRead, 0, "AI model response_read"},
		{domainrepo.AIModelErrorResponseLimit, 0, "AI model response_limit"},
		{domainrepo.AIModelErrorInvalidResponse, 0, "AI model invalid_response"},
		{domainrepo.AIModelErrorHTTP, 100, "AI model http_status 100"},
		{domainrepo.AIModelErrorHTTP, 599, "AI model http_status 599"},
		{domainrepo.AIModelErrorHTTP, 99, "AI model http_status"},
		{domainrepo.AIModelErrorHTTP, 600, "AI model http_status"},
		{aiDiagnosticSecret, 503, "AI model invalid_response"},
		{"", 0, "AI model invalid_response"},
	} {
		err := &domainrepo.AIModelError{Kind: sample.kind, HTTPStatus: sample.status}
		if err.Error() != sample.text {
			t.Fatalf("unexpected safe text: %q", err.Error())
		}
	}
	var nilError *domainrepo.AIModelError
	if nilError.Error() != "AI model invalid_response" {
		t.Fatal("nil error has unsafe text")
	}
}

func TestAIProvidersClassifyTransportFailuresWithoutCause(t *testing.T) {
	for _, sample := range []struct {
		name string
		err  error
		kind string
	}{
		{"connection", &url.Error{Op: aiDiagnosticSecret, URL: "https://" + aiDiagnosticSecret, Err: errors.New(aiDiagnosticSecret)}, domainrepo.AIModelErrorConnection},
		{"wrapped_deadline", fmt.Errorf(aiDiagnosticSecret+": %w", context.DeadlineExceeded), domainrepo.AIModelErrorTimeout},
		{"wrapped_cancel", fmt.Errorf(aiDiagnosticSecret+": %w", context.Canceled), domainrepo.AIModelErrorCanceled},
		{"net_timeout", aiDiagnosticTimeout{}, domainrepo.AIModelErrorTimeout},
	} {
		t.Run(sample.name, func(t *testing.T) {
			transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) { return nil, sample.err })
			for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0) {
				t.Run(provider.name, func(t *testing.T) {
					answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
					assertAIModelDiagnostic(t, answer, err, sample.kind, 0)
				})
			}
		})
	}
}

func TestAIProvidersClassifyRequestContextAndClientTimeout(t *testing.T) {
	for _, sample := range []struct {
		name string
		kind string
	}{
		{"canceled_context", domainrepo.AIModelErrorCanceled},
		{"expired_context", domainrepo.AIModelErrorTimeout},
		{"client_timeout", domainrepo.AIModelErrorTimeout},
	} {
		t.Run(sample.name, func(t *testing.T) {
			transport := aiDiagnosticRoundTripper(func(request *http.Request) (*http.Response, error) {
				if sample.name == "client_timeout" {
					<-request.Context().Done()
					return nil, fmt.Errorf(aiDiagnosticSecret+": %w", request.Context().Err())
				}
				return nil, errors.New(aiDiagnosticSecret)
			})
			for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, time.Millisecond) {
				t.Run(provider.name, func(t *testing.T) {
					ctx := context.Background()
					if sample.name == "canceled_context" {
						var cancel context.CancelFunc
						ctx, cancel = context.WithCancel(ctx)
						cancel()
					} else if sample.name == "expired_context" {
						var cancel context.CancelFunc
						ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
						defer cancel()
					}
					answer, err := provider.repo.Reply(ctx, aiDiagnosticSecret, nil)
					assertAIModelDiagnostic(t, answer, err, sample.kind, 0)
					if sample.name == "client_timeout" && ctx.Err() != nil {
						t.Fatal("client timeout unexpectedly expired the caller context")
					}
				})
			}
		})
	}
}

func TestAIProvidersClassifyHTTPStatusWithoutReadingBody(t *testing.T) {
	for _, status := range []int{302, 401, 429, 503, 999} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			readBody := false
			transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(aiDiagnosticRoundTripBody(func([]byte) (int, error) {
					readBody = true
					return 0, errors.New(aiDiagnosticSecret)
				}))}, nil
			})
			for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0) {
				t.Run(provider.name, func(t *testing.T) {
					answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
					expected := status
					if status > 599 {
						expected = 0
					}
					assertAIModelDiagnostic(t, answer, err, domainrepo.AIModelErrorHTTP, expected)
					if readBody {
						t.Fatal("HTTP error body was read")
					}
				})
			}
		})
	}
}

type aiDiagnosticRoundTripBody func([]byte) (int, error)

func (f aiDiagnosticRoundTripBody) Read(data []byte) (int, error) { return f(data) }

func TestAIProvidersClassifyJSONReadAndSizeFailures(t *testing.T) {
	for _, sample := range []struct {
		name string
		body func() io.Reader
		kind string
	}{
		{"malformed", func() io.Reader { return strings.NewReader(aiDiagnosticSecret) }, domainrepo.AIModelErrorInvalidResponse},
		{"read_error", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(aiDiagnosticSecret), errors.New(aiDiagnosticSecret)}
		}, domainrepo.AIModelErrorResponseRead},
		{"read_timeout", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(aiDiagnosticSecret), aiDiagnosticTimeout{}}
		}, domainrepo.AIModelErrorTimeout},
		{"read_canceled", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(aiDiagnosticSecret), fmt.Errorf(aiDiagnosticSecret+": %w", context.Canceled)}
		}, domainrepo.AIModelErrorCanceled},
		{"byte_limit", func() io.Reader { return strings.NewReader(strings.Repeat(" ", aiModelResponseMaxBytes+1)) }, domainrepo.AIModelErrorResponseLimit},
	} {
		t.Run(sample.name, func(t *testing.T) {
			transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(sample.body())}, nil
			})
			for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0) {
				t.Run(provider.name, func(t *testing.T) {
					answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
					assertAIModelDiagnostic(t, answer, err, sample.kind, 0)
				})
			}
		})
	}
}

func TestAIProvidersPreserveJSONByteAndAnswerLimits(t *testing.T) {
	for _, oversizedAnswer := range []bool{false, true} {
		answer := "答复"
		if oversizedAnswer {
			answer = strings.Repeat("长", consts.AIAnswerMaxRunes+1)
		}
		transport := aiDiagnosticRoundTripper(func(request *http.Request) (*http.Response, error) {
			var body string
			switch {
			case strings.HasSuffix(request.URL.Path, "/responses"):
				body = fmt.Sprintf(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":%q}]}]}`, answer)
			case strings.HasSuffix(request.URL.Path, "/chat/completions"):
				body = fmt.Sprintf(`{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, answer)
			case strings.HasSuffix(request.URL.Path, ":streamGenerateContent") || strings.HasSuffix(request.URL.Path, ":generateContent"):
				body = fmt.Sprintf(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, answer)
			default:
				body = fmt.Sprintf(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":%q}]}`, answer)
			}
			body += strings.Repeat(" ", aiModelResponseMaxBytes-len(body))
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0) {
			t.Run(fmt.Sprintf("%s/oversized_answer_%t", provider.name, oversizedAnswer), func(t *testing.T) {
				text, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
				if oversizedAnswer {
					assertAIModelDiagnostic(t, text, err, domainrepo.AIModelErrorResponseLimit, 0)
				} else if err != nil || text != answer {
					t.Fatalf("valid body at the byte limit rejected: %q %v", text, err)
				}
			})
		}
	}
}

func TestAIStreamingProvidersClassifyReadAndSizeFailures(t *testing.T) {
	for _, sample := range []struct {
		name string
		body func() io.Reader
		kind string
	}{
		{"malformed", func() io.Reader { return strings.NewReader("data: " + aiDiagnosticSecret + "\n\n") }, domainrepo.AIModelErrorInvalidResponse},
		{"read_error", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(": comment\n"), errors.New(aiDiagnosticSecret)}
		}, domainrepo.AIModelErrorResponseRead},
		{"read_timeout", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(": comment\n"), aiDiagnosticTimeout{}}
		}, domainrepo.AIModelErrorTimeout},
		{"read_canceled", func() io.Reader {
			return aiDiagnosticReadError{strings.NewReader(": comment\n"), context.Canceled}
		}, domainrepo.AIModelErrorCanceled},
		{"line_limit", func() io.Reader { return strings.NewReader(strings.Repeat("x", 1<<20)) }, domainrepo.AIModelErrorResponseLimit},
		{"byte_limit", func() io.Reader {
			return strings.NewReader(strings.Repeat(": comment\n", (aiModelResponseMaxBytes/10)+1))
		}, domainrepo.AIModelErrorResponseLimit},
		{"incomplete", func() io.Reader { return strings.NewReader(": comment\n") }, domainrepo.AIModelErrorInvalidResponse},
	} {
		t.Run(sample.name, func(t *testing.T) {
			transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(sample.body())}, nil
			})
			for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0)[:2] {
				t.Run(provider.name, func(t *testing.T) {
					answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
					assertAIModelDiagnostic(t, answer, err, sample.kind, 0)
				})
			}
		})
	}
}

func TestAIProvidersRejectInvalidRequestWithoutEndpoint(t *testing.T) {
	visits := 0
	transport := aiDiagnosticRoundTripper(func(*http.Request) (*http.Response, error) {
		visits++
		return nil, errors.New(aiDiagnosticSecret)
	})
	for _, provider := range aiDiagnosticProviders("://"+aiDiagnosticSecret, transport, 0) {
		t.Run(provider.name, func(t *testing.T) {
			answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, []do.AIModelMessage{{Role: "user", Content: aiDiagnosticSecret}})
			assertAIModelDiagnostic(t, answer, err, domainrepo.AIModelErrorInvalidRequest, 0)
		})
	}
	if visits != 0 {
		t.Fatal("invalid request reached the transport")
	}
}

func TestAIStreamingProvidersPreserveCompletionAtByteBoundary(t *testing.T) {
	transport := aiDiagnosticRoundTripper(func(request *http.Request) (*http.Response, error) {
		var events string
		if strings.HasSuffix(request.URL.Path, "/responses") {
			events = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"答复\"}]}]}}\n\ndata: [DONE]\n\n"
		} else {
			events = "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"答复\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		}
		// 完成事件位于原读取上限内；后续无关字节不改变既有完成行为。
		comments := strings.Repeat(": comment\n", (aiModelResponseMaxBytes-len(events))/10)
		body := comments + events + strings.Repeat(" ", 100)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, provider := range aiDiagnosticProviders("https://"+aiDiagnosticSecret, transport, 0)[:2] {
		t.Run(provider.name, func(t *testing.T) {
			answer, err := provider.repo.Reply(context.Background(), aiDiagnosticSecret, nil)
			if err != nil || answer != "答复" {
				t.Fatalf("completed stream at byte boundary rejected: %q %v", answer, err)
			}
		})
	}
}
