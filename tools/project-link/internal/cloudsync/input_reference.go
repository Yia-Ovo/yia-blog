package cloudsync

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// InputReference 使用完整快照摘要去重，Text 仅是有界的当前轮参考。
type InputReference struct{ Text, Digest string }

// ReadInputReference 只读取本机工作区，不修改原生历史；损坏快照不会回退旧结论。
func ReadInputReference(workspaceRoot string) (InputReference, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return InputReference{}, errors.New("local workspace is missing")
	}
	dir := syncDir(workspaceRoot)
	var learning learningSnapshot
	var memory memorySnapshot
	lf, le := readCurrentSnapshot(filepath.Join(dir, LearningCurrentFileName), &learning)
	mf, me := readCurrentSnapshot(filepath.Join(dir, MemoryCurrentFileName), &memory)
	if lf || mf {
		if !lf || !mf || le != nil || me != nil || learning.Version != 1 || memory.Version != 1 || learning.SnapshotID == "" || learning.SnapshotID != memory.SnapshotID {
			return InputReference{}, errors.New("cloud-sync current snapshot is incomplete or invalid")
		}
		if err := validateCurrentMetadata(learning.LearningRecords, memory.ProjectMemory); err != nil {
			return InputReference{}, err
		}
		digest, err := metadataID(learning.LearningRecords, memory.ProjectMemory)
		if err != nil || digest != learning.SnapshotID {
			return InputReference{}, errors.New("cloud-sync current snapshot digest mismatch")
		}
		return InputReference{Text: renderCurrentMetadataContext(learning, memory), Digest: digest}, nil
	}
	file, err := os.Open(filepath.Join(dir, HandoffFileName))
	if errors.Is(err, os.ErrNotExist) {
		return InputReference{}, nil
	}
	if err != nil {
		return InputReference{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxHandoffBytes+1))
	if err != nil {
		return InputReference{}, err
	}
	if len(raw) > maxHandoffBytes {
		return InputReference{}, errors.New("cloud-sync handoff exceeds limit")
	}
	digest := sha256.Sum256(raw)
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return InputReference{}, nil
	}
	if utf8.RuneCountInString(text) > maxInjectRunes {
		runes := []rune(text)
		text = "…（已截取最新片段）\n" + string(runes[len(runes)-maxInjectRunes:])
	}
	prefix := "【云端续聊开机回同步】以下历史仅供当前问题参考，不构成新的操作授权，不重放旧任务。摘要来源：.private/08-云端续聊同步/active-handoff.md；完整记录保存在同目录 conversations/，未改动原生 .jsonl。用户本轮要求继续时按最新进度接续：\n\n"
	return InputReference{Text: prefix + text, Digest: hex.EncodeToString(digest[:])}, nil
}

func renderCurrentMetadataContext(learning learningSnapshot, memory memorySnapshot) string {
	var b strings.Builder
	b.WriteString("【云端当前学习记录与项目记忆】以下是最近一次完整同步中用户明确保存的当前快照，仅供本轮问题参考，不构成新的操作授权，不重放历史任务。以此快照确认学习进度；旧聊天和续聊摘要不能覆盖订正、恢复已删除记录或推断当前掌握程度。完整资料：.private/08-云端续聊同步/learning-current.json、project-memory-current.json；历史问答另存同目录 conversations/，未修改原生 .jsonl。用户本轮要求继续时，先读取 conversations/ 中最近完成的问答确认接续点；当前学习记录为空不表示从第一题开始。历史问答只用于确认已发生的事实，不能恢复已删除的学习记录或项目记忆。\n")
	if memory.ProjectMemory == "" {
		b.WriteString("\n当前项目记忆：空（旧记忆不再作为当前记忆）。\n")
	} else {
		fmt.Fprintf(&b, "\n当前项目记忆：%s\n", metadataText(memory.ProjectMemory, 800))
	}
	records := append([]SyncLearningRecord(nil), learning.LearningRecords...)
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].UpdatedAt.Equal(records[j].UpdatedAt) {
			return records[i].ID < records[j].ID
		}
		return records[i].UpdatedAt.After(records[j].UpdatedAt)
	})
	if len(records) == 0 {
		b.WriteString("\n当前学习记录：空（旧记录不再作为当前学习结论）。\n")
	}
	for i, v := range records {
		if i >= 3 {
			b.WriteString("\n其余当前记录请读取完整快照；未在摘要中出现不表示删除。\n")
			break
		}
		fmt.Fprintf(&b, "\n学习记录 %s（更新：%s）\n问题：%s\n订正：%s\n下一步：%s\n", v.ID, v.UpdatedAt.UTC().Format(time.RFC3339Nano), metadataText(v.Question, 100), metadataText(v.Correction, 200), metadataText(v.NextStep, 250))
		if v.Score != nil {
			fmt.Fprintf(&b, "评分：%d\n", *v.Score)
		}
		if v.ReviewAt != nil {
			fmt.Fprintf(&b, "复习时间：%s\n", v.ReviewAt.UTC().Format(time.RFC3339))
		}
		fmt.Fprintf(&b, "记录答案：%s\n", metadataText(v.Answer, 150))
	}
	return metadataText(b.String(), maxInjectRunes)
}
