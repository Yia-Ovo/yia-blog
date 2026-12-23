package service

import "blog-server/domain/repo"

const (
	aiFailureQuotaHint    = "本次尝试已计入额度。"
	aiFailureRefundedHint = "本次未消耗每日额度。"
	aiGenericFailureReply = "回答暂时未完成，请稍后重新发送。" + aiFailureQuotaHint
)

// aiFailureReply 只在模型调用阶段选择固定提示，原始错误内容不进入回答。
func aiFailureReply(stage string, err error) string {
	return aiFailureReplyWithRefund(stage, err, false)
}

func aiFailureReplyWithRefund(stage string, err error, refunded bool) string {
	hint := aiFailureQuotaHint
	if refunded {
		hint = aiFailureRefundedHint
	}
	if stage != "model" {
		return "回答暂时未完成，请稍后重新发送。" + hint
	}
	info := aiDiagnosticError(err)
	var message string
	switch info.kind {
	case repo.AIModelErrorTimeout:
		message = "回答等待超时，请稍后重新发送。"
	case repo.AIModelErrorConnection:
		message = "暂时连接不上模型服务，请稍后重新发送。"
	case repo.AIModelErrorHTTP:
		switch info.httpStatus {
		case 429:
			message = "模型服务请求较多，请稍后重试，避免连续发送。"
		case 500, 502, 503, 504:
			message = "模型服务暂时不可用，请稍后重新发送。"
		}
	case "unavailable":
		message = "模型服务暂时不可用，请稍后重新发送。"
	case repo.AIModelErrorCanceled:
		message = "本次回答已中断，请稍后重新发送。"
	case repo.AIModelErrorResponseRead, repo.AIModelErrorResponseLimit, repo.AIModelErrorInvalidResponse:
		message = "模型回答未完整返回，请稍后重新发送。"
	}
	if message == "" {
		return "回答暂时未完成，请稍后重新发送。" + hint
	}
	return message + hint
}
