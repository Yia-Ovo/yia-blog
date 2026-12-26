package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"yia-link/internal/state"
)

// prepareInputReference 不改变领取输入或终端历史，只对发给引擎的当前轮加参考。
func (w *Worker) prepareInputReference(ctx context.Context, binding state.Binding, epoch uint64) string {
	if w.cfg.InputReference == nil {
		return ""
	}
	refreshCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	text, digest, err := w.cfg.InputReference(refreshCtx, binding)
	cancel()
	if err != nil {
		w.cfg.Logf("input reference refresh warning; using available verified context: %v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil || (strings.TrimSpace(text) != "" && digest != "") {
		w.referenceText, w.referenceDigest = text, digest
	}
	if ctx.Err() != nil || epoch != w.binding.SwitchEpoch || w.uncertainBlocked || w.stopping {
		return ""
	}
	reference, stateDigest := w.referenceText, w.referenceDigest
	if err != nil {
		prefix := "【本次云端资料暂不可核验】本次同步失败；以下仅为上次完整同步的参考，不能视为当前最新学习记录或项目记忆。不要依据旧资料推断掌握程度、恢复已删除记录或重放历史任务；以本轮用户指示为准。\n\n"
		if status, ok := err.(interface{ ReferenceStatusPrefix() string }); ok {
			prefix = status.ReferenceStatusPrefix()
		}
		reference = prefix + reference
		statusDigest := sha256.Sum256([]byte(prefix))
		stateDigest += ":unverified:" + hex.EncodeToString(statusDigest[:])
	}
	if stateDigest == "" || (w.referenceSentDigest == stateDigest && w.referenceSentEpoch == epoch) {
		return ""
	}
	w.referenceSentDigest, w.referenceSentEpoch = stateDigest, epoch
	return reference
}

// forgetUnacceptedReference 失败后仅让下一条真实输入重新带参考，绝不重放失败任务。
func (w *Worker) forgetUnacceptedReference(epoch uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.referenceSentEpoch == epoch {
		w.referenceSentDigest = ""
		w.referenceSentEpoch = 0
	}
}
