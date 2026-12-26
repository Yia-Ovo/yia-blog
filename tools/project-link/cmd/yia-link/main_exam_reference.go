package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"yia-link/internal/cloudsync"
	"yia-link/internal/localmemory"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// referenceStatusError 分别说明云端和本机资料的核验状态，不伪造云端完整快照。
type referenceStatusError struct{ cloudErr, localErr error }

func (e *referenceStatusError) Error() string { return errors.Join(e.cloudErr, e.localErr).Error() }
func (e *referenceStatusError) Unwrap() []error {
	var causes []error
	if e.cloudErr != nil {
		causes = append(causes, e.cloudErr)
	}
	if e.localErr != nil {
		causes = append(causes, e.localErr)
	}
	return causes
}
func (e *referenceStatusError) ReferenceStatusPrefix() string {
	var b strings.Builder
	if e.cloudErr != nil {
		b.WriteString("【本次云端资料暂不可核验】本次云端同步失败；云端内容仅为上次完整同步的参考。标为“本机已核对历史”的公考长期记忆经过独立本机核验，可供本轮接续；它不代表本次云端完整快照。不要据旧云端资料恢复已删除记录、推断当前掌握程度或重放历史任务。\n\n")
	}
	if e.localErr != nil {
		b.WriteString("【本机公考长期记忆暂不可核验】当前不使用未通过校验的本机记录，也不从旧参考恢复该记录。此状态与云端资料独立；以用户本轮要求为准。\n\n")
	}
	return b.String()
}

func combinedInputReference(ctx context.Context, cf commonFlags, binding state.Binding) (cloudsync.InputReference, bool, error) {
	cloud, cloudErr := refreshLocalReference(ctx, cf, binding)
	if cloudErr != nil {
		cached, err := cloudsync.ReadInputReference(binding.LocalRoot)
		if err == nil {
			cloud = cached
		}
	}
	// 保留未持有binding的旧调用兼容；生产daemon/attach均有已校验LinkID。
	if !protocol.IsValidProjectLinkID(binding.LinkID) {
		return cloud, false, cloudErr
	}
	local, localErr := localmemory.ReadExamReference(binding)
	studyText, studyDigest, studyPresent, studyErr := sharedStudyReference(ctx, cf, binding)
	if studyPresent {
		// 同主题的服务器记忆优先，旧本机摘要不覆盖手机更新。
		local.Text, local.Digest = studyText, studyDigest
		localErr = studyErr
	}
	canonical, _ := json.Marshal(struct{ Cloud, Local string }{cloud.Digest, local.Digest})
	digest := sha256.Sum256(canonical)
	text := cloud.Text
	if local.Text != "" {
		if text != "" {
			text += "\n\n"
		}
		text += local.Text
	}
	reference := cloudsync.InputReference{Text: text, Digest: hex.EncodeToString(digest[:])}
	if cloudErr != nil || localErr != nil {
		return reference, local.Present, &referenceStatusError{cloudErr: cloudErr, localErr: localErr}
	}
	return reference, local.Present, nil
}
