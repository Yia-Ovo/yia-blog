package repo

import "strconv"

const (
	AIModelErrorTimeout          = "timeout"
	AIModelErrorCanceled         = "canceled"
	AIModelErrorConnection       = "connection"
	AIModelErrorHTTP             = "http_status"
	AIModelErrorInvalidRequest   = "invalid_request"
	AIModelErrorResponseRead     = "response_read"
	AIModelErrorResponseLimit    = "response_limit"
	AIModelErrorInvalidResponse  = "invalid_response"
	AIModelErrorModelUnavailable = "model_unavailable"
)

// AIModelError 只携带安全诊断分类与 HTTP 状态，不保存上游正文、地址或原始错误。
type AIModelError struct {
	Kind       string
	HTTPStatus int
}

// Error 仅输出固定分类与有效 HTTP 状态，防止未知字段进入日志或响应。
func (e *AIModelError) Error() string {
	kind := AIModelErrorInvalidResponse
	if e != nil {
		switch e.Kind {
		case AIModelErrorTimeout, AIModelErrorCanceled, AIModelErrorConnection,
			AIModelErrorHTTP, AIModelErrorInvalidRequest, AIModelErrorResponseRead,
			AIModelErrorResponseLimit, AIModelErrorInvalidResponse, AIModelErrorModelUnavailable:
			kind = e.Kind
		}
		if kind == AIModelErrorHTTP && e.HTTPStatus >= 100 && e.HTTPStatus <= 599 {
			return "AI model " + kind + " " + strconv.Itoa(e.HTTPStatus)
		}
	}
	return "AI model " + kind
}
