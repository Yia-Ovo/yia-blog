package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"
)

var aiLogIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
var aiLogModelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)
var errAIModelUnavailable = errors.New("AI model unavailable")

// aiGenerationTrace 只记录关联字段与阶段状态，不接收问题、记忆、回答或凭据。
type aiGenerationTrace struct {
	log          *zap.Logger
	started      time.Time
	modelElapsed time.Duration
}

func newAIGenerationTrace(log *zap.Logger, cmd AISendCommand, conversation do.AIConversation, model string) *aiGenerationTrace {
	if log == nil {
		log = zap.NewNop()
	}
	key := conversation.ModelKey
	switch key {
	case consts.AIModelDefault, consts.AIModelGemini, consts.AIModelCC, consts.AIModelSol:
	default:
		key = "unknown"
	}
	if !aiLogModelPattern.MatchString(model) || strings.Contains(model, "://") {
		model = "unknown"
	}
	trace := &aiGenerationTrace{log: log.With(
		zap.String("request_id", aiLogID(cmd.RequestID)),
		zap.String("conversation_id", aiLogID(conversation.ID)),
		zap.String("model_key", key), zap.String("model", model),
	), started: time.Now()}
	trace.log.Info("[APP] AI 请求开始", zap.String("event", "started"))
	return trace
}

// aiLogID 仅替换不适合日志的字段，不参与请求校验或领域授权。
func aiLogID(value string) string {
	if !aiLogIDPattern.MatchString(value) {
		return "invalid"
	}
	return value
}

func aiElapsedMillis(duration time.Duration) int64 {
	if duration < 0 {
		return 0
	}
	return duration.Milliseconds()
}

type aiDiagnosticErrorInfo struct {
	kind       string
	code       int
	httpStatus int
}

// aiDiagnosticError 不格式化原始错误，避免路径、JSON 值或上游正文进入日志。
func aiDiagnosticError(err error) aiDiagnosticErrorInfo {
	result := aiDiagnosticErrorInfo{kind: "internal"}
	if errors.Is(err, errAIModelUnavailable) {
		result.kind = "unavailable"
		return result
	}
	var provider *repo.AIModelError
	if errors.As(err, &provider) && provider != nil {
		switch provider.Kind {
		case repo.AIModelErrorTimeout, repo.AIModelErrorCanceled, repo.AIModelErrorConnection,
			repo.AIModelErrorHTTP, repo.AIModelErrorInvalidRequest, repo.AIModelErrorResponseRead,
			repo.AIModelErrorResponseLimit, repo.AIModelErrorInvalidResponse:
			result.kind = provider.Kind
		}
		if result.kind == repo.AIModelErrorHTTP && provider.HTTPStatus >= 100 && provider.HTTPStatus <= 599 {
			result.httpStatus = provider.HTTPStatus
		}
		return result
	}
	if errors.Is(err, context.DeadlineExceeded) {
		result.kind = "timeout"
		return result
	}
	if errors.Is(err, context.Canceled) {
		result.kind = "canceled"
		return result
	}
	var errno common.Errno
	if errors.As(err, &errno) {
		result.kind = "business"
		if errno.Code >= 100 && errno.Code <= 99999 {
			result.code = errno.Code
		}
		return result
	}
	var network net.Error
	if errors.As(err, &network) {
		result.kind = "connection"
		if network.Timeout() {
			result.kind = "timeout"
		}
	} else if errors.Is(err, os.ErrPermission) {
		result.kind = "permission"
	} else if errors.Is(err, os.ErrNotExist) {
		result.kind = "not_found"
	}
	return result
}

func (t *aiGenerationTrace) failure(stage string, stageStarted time.Time, err error) {
	switch stage {
	case "access", "knowledge", "web_search", "model", "save", "shared", "bridge", "study":
	default:
		stage = "unknown"
	}
	info := aiDiagnosticError(err)
	fields := []zap.Field{zap.String("event", "stage_failed"), zap.String("stage", stage),
		zap.String("error_kind", info.kind), zap.Int64("elapsed_ms", aiElapsedMillis(time.Since(t.started))),
		zap.Int64("stage_elapsed_ms", aiElapsedMillis(time.Since(stageStarted)))}
	if info.code != 0 {
		fields = append(fields, zap.Int("error_code", info.code))
	}
	if info.httpStatus != 0 {
		fields = append(fields, zap.Int("provider_http_status", info.httpStatus))
	}
	if stage == "save" {
		t.log.Error("[APP] AI 阶段失败", fields...)
	} else {
		t.log.Warn("[APP] AI 阶段失败", fields...)
	}
}

func (t *aiGenerationTrace) finish(failed, saved, syncPending, bridgePending bool) {
	outcome := "completed"
	if !saved {
		outcome = "save_failed"
	} else if failed {
		outcome = "failed"
	} else if syncPending || bridgePending {
		outcome = "saved_sync_pending"
	}
	fields := []zap.Field{zap.String("event", "finished"), zap.String("outcome", outcome),
		zap.Int64("elapsed_ms", aiElapsedMillis(time.Since(t.started))), zap.Int64("model_elapsed_ms", aiElapsedMillis(t.modelElapsed)),
		zap.Bool("generation_failed", failed), zap.Bool("reply_saved", saved),
		zap.Bool("shared_sync_pending", syncPending), zap.Bool("bridge_sync_pending", bridgePending)}
	if outcome == "completed" {
		t.log.Info("[APP] AI 请求结束", fields...)
	} else {
		t.log.Warn("[APP] AI 请求结束", fields...)
	}
}
