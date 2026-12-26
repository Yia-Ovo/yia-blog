package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yia-link/internal/client"
	"yia-link/internal/localmemory"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/studymemory"
	"yia-link/internal/worker"
)

func studyController(cf commonFlags) (*studymemory.Controller, error) {
	if strings.TrimSpace(cf.server) == "" || strings.TrimSpace(cf.token) == "" {
		return nil, errors.New("服务器和设备凭据未配置，长期记忆未同步")
	}
	api, err := client.NewHTTPClient(cf.server, cf.token, nil)
	if err != nil {
		return nil, err
	}
	return studymemory.New(api, cf.token), nil
}

func activeStudy(cf commonFlags, binding state.Binding, controller *studymemory.Controller) bool {
	if cf.study == protocol.DefaultStudyTopic || cf.study == binding.ProjectID+":"+protocol.DefaultStudyTopic {
		return true
	}
	if controller.Active(binding) {
		return true
	}
	ref, err := localmemory.ReadExamReference(binding)
	return err == nil && ref.Present
}

func daemonMemoryCommand(cf commonFlags) func(context.Context, state.Binding, protocol.InputView) (worker.ExecResult, bool, error) {
	return func(ctx context.Context, binding state.Binding, input protocol.InputView) (worker.ExecResult, bool, error) {
		if strings.TrimSpace(input.Content) != "长期记忆化" || len(input.AttachmentIDs) != 0 {
			return worker.ExecResult{}, false, nil
		}
		controller, err := studyController(cf)
		if err != nil {
			return worker.ExecResult{Status: protocol.InputFailed, Message: err.Error()}, true, nil
		}
		message, handled, err := controller.SaveCommand(ctx, binding, input)
		if err != nil {
			var persisted *studymemory.PersistedError
			if errors.As(err, &persisted) {
				if persisted.RequestID == input.RequestID {
					return worker.ExecResult{Status: protocol.InputCompleted, Answer: err.Error(), Message: "shared study checkpoint persisted; local completion pending"}, handled, nil
				}
				return worker.ExecResult{Status: protocol.InputFailed, Message: "上一回合已保存，但本轮保存未启动：" + err.Error()}, handled, nil
			}
			var apiError *client.APIError
			if errors.As(err, &apiError) {
				return worker.ExecResult{Status: protocol.InputFailed, Message: "本轮长期记忆未保存：" + err.Error()}, handled, nil
			}
			var pending *studymemory.CheckpointPendingError
			if errors.As(err, &pending) {
				return worker.ExecResult{Status: protocol.InputUncertain, Message: "长期记忆保存结果待核对，请先检查服务器回执；不要重跑模型。"}, handled, err
			}
			return worker.ExecResult{Status: protocol.InputFailed, Message: "本轮长期记忆未保存：" + err.Error()}, handled, nil
		}
		return worker.ExecResult{Status: protocol.InputCompleted, Answer: message, Message: "shared study checkpoint persisted"}, handled, nil
	}
}

func daemonStudyTurn(cf commonFlags) func(context.Context, state.Binding, protocol.InputView, string) error {
	return func(ctx context.Context, binding state.Binding, input protocol.InputView, answer string) error {
		controller, err := studyController(cf)
		if err != nil {
			return nil
		}
		if !activeStudy(cf, binding, controller) {
			return nil
		}
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return controller.RecordTurn(syncCtx, binding, input, answer)
	}
}

func daemonStudyPrepare(cf commonFlags) func(context.Context, state.Binding, protocol.InputView) (string, error) {
	return func(ctx context.Context, binding state.Binding, input protocol.InputView) (string, error) {
		controller, err := studyController(cf)
		if err != nil {
			ref, readErr := localmemory.ReadExamReference(binding)
			if cf.study == protocol.DefaultStudyTopic || cf.study == binding.ProjectID+":"+protocol.DefaultStudyTopic || (readErr == nil && ref.Present) {
				return "", err
			}
			return "", nil
		}
		if !activeStudy(cf, binding, controller) {
			return "", nil
		}
		prepareCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		snapshot, err := controller.PrepareInput(prepareCtx, binding, input)
		if err != nil {
			return "", err
		}
		return studymemory.Reference(snapshot, false), nil
	}
}

func daemonStudyAbort(cf commonFlags) func(context.Context, state.Binding, protocol.InputView) error {
	return func(_ context.Context, binding state.Binding, input protocol.InputView) error {
		controller, err := studyController(cf)
		if err != nil {
			return nil
		}
		return controller.DiscardPrepared(binding, input)
	}
}

type separateStudyReferenceKey struct{}

// daemonModelInputReference 保留普通云端资料，训练模型不再另拉共享版本或混入旧本机同主题摘要。
func daemonModelInputReference(cf commonFlags) func(context.Context, state.Binding) (string, string, error) {
	base := daemonInputReference(cf)
	return func(ctx context.Context, binding state.Binding) (string, string, error) {
		controller, err := studyController(cf)
		if err == nil && activeStudy(cf, binding, controller) {
			ctx = context.WithValue(ctx, separateStudyReferenceKey{}, true)
		}
		return base(ctx, binding)
	}
}

func sharedStudyReference(ctx context.Context, cf commonFlags, binding state.Binding) (text, digest string, present bool, err error) {
	if separate, _ := ctx.Value(separateStudyReferenceKey{}).(bool); separate {
		return "", "shared-study-prepared-separately", true, nil
	}
	controller, err := studyController(cf)
	if err != nil || !activeStudy(cf, binding, controller) {
		return "", "", false, nil
	}
	pullCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	snapshot, err := controller.Refresh(pullCtx, binding)
	stale := err != nil
	if err != nil {
		cached, cacheErr := controller.Cached(binding)
		if cacheErr != nil {
			return "", "", false, err
		}
		snapshot = cached
	}
	if snapshot.Revision == 0 {
		return "", "", false, err
	}
	text = studymemory.Reference(snapshot, stale)
	raw, _ := json.Marshal(snapshot)
	hash := sha256.Sum256(raw)
	digest = hex.EncodeToString(hash[:])
	if stale {
		digest += ":cached"
	}
	return text, digest, true, err
}
