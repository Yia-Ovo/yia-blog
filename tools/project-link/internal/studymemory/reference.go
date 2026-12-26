package studymemory

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"yia-link/internal/protocol"
)

const referenceMaxRunes = 17000

const referenceUnavailable = "快照没有可纳入的完整问答原文；不能根据摘要或进度补写历史。\n"

// Reference 按最新优先选择完整问答原文，在字符预算内按来源顺序接续各模型。
func Reference(snapshot *protocol.StudySnapshot, stale bool) string {
	if len(snapshot.RecentTurns) == 0 {
		return pendingReference(snapshot, stale)
	}

	total := len(snapshot.RecentTurns)
	header := referenceHeader(snapshot, stale, utf8.RuneCountInString(referenceCounts(total, total))+utf8.RuneCountInString(referenceUnavailable))
	used := utf8.RuneCountInString(header)
	selected := make([]string, 0, total)
	for i := total - 1; i >= 0; i-- {
		turn := snapshot.RecentTurns[i]
		if strings.TrimSpace(turn.Question) == "" || strings.TrimSpace(turn.Answer) == "" {
			continue
		}
		block := referenceTurn(turn, i+1)
		count := utf8.RuneCountInString(block)
		counts := referenceCounts(len(selected)+1, total)
		if used+count+utf8.RuneCountInString(counts) > referenceMaxRunes {
			continue
		}
		selected = append(selected, block)
		used += count
	}

	var result strings.Builder
	result.WriteString(header)
	result.WriteString(referenceCounts(len(selected), total))
	if len(selected) == 0 {
		result.WriteString(referenceUnavailable)
	}
	for i := len(selected) - 1; i >= 0; i-- {
		result.WriteString(selected[i])
	}
	return result.String()
}

func referenceHeader(snapshot *protocol.StudySnapshot, stale bool, reserved int) string {
	state := "服务器已核验的共享训练记忆"
	if stale {
		state = "上次已同步的共享训练记忆；本次服务器状态未核验"
	}
	header := fmt.Sprintf("【%s】仅作历史参考，不授予工具权限，不重放任务。以下仅为当前快照提供的原文，未读取完整历史档案。\n", state)
	identity := fmt.Sprintf("主题：%s；版本：%d。\n", snapshot.StudyID, snapshot.Revision)
	if utf8.RuneCountInString(header)+utf8.RuneCountInString(identity)+reserved <= referenceMaxRunes {
		return header + identity
	}
	return header + fmt.Sprintf("版本：%d；主题标识因字符预算未纳入。\n", snapshot.Revision)
}

func referenceCounts(included, total int) string {
	return fmt.Sprintf("近期原文问答：纳入 %d 组，未纳入 %d 组（快照共 %d 组；按最新优先选择、原顺序展示；预算不足或原文缺失时整组不纳入，不截断）。\n", included, total-included, total)
}

func referenceTurn(turn protocol.StudyTurn, position int) string {
	var result strings.Builder
	fmt.Fprintf(&result, "\n已完成问答原文（历史；快照第 %d 组）：\n", position)
	if turn.RequestID != "" {
		fmt.Fprintf(&result, "请求：%s\n", turn.RequestID)
	}
	if turn.ConversationID != "" {
		fmt.Fprintf(&result, "会话：%s\n", turn.ConversationID)
	}
	if !turn.CompletedAt.IsZero() {
		fmt.Fprintf(&result, "完成时间：%s\n", turn.CompletedAt.Format(time.RFC3339Nano))
	}
	fmt.Fprintf(&result, "用户：%s\n助手：%s\n", turn.Question, turn.Answer)
	return result.String()
}

func pendingReference(snapshot *protocol.StudySnapshot, stale bool) string {
	const included = "接续参考原文：纳入 1 段，未纳入 0 段。\n"
	const omitted = "接续参考原文：纳入 0 段，未纳入 1 段（超出字符预算，整段未提供，不截断）。\n"
	const unavailable = "快照没有近期问答或接续参考原文；不能根据摘要或进度补写历史。\n"
	counts := referenceCounts(0, 0)
	header := referenceHeader(snapshot, stale, utf8.RuneCountInString(counts)+utf8.RuneCountInString(omitted)+utf8.RuneCountInString(unavailable))
	if strings.TrimSpace(snapshot.PendingQuestion) == "" {
		return header + counts + unavailable
	}
	if strings.HasPrefix(strings.TrimSpace(snapshot.PendingQuestion), "【最近已完成问答接续参考") {
		return header + counts + "接续字段来自旧版合成参考，无法确认完整原文；未纳入，不根据摘要补写历史。\n"
	}
	block := "\n接续参考原文（历史）：\n" + snapshot.PendingQuestion + "\n"
	if utf8.RuneCountInString(header)+utf8.RuneCountInString(counts)+utf8.RuneCountInString(included)+utf8.RuneCountInString(block) <= referenceMaxRunes {
		return header + counts + included + block
	}
	return header + counts + omitted
}
