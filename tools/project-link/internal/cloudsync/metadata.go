package cloudsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	LearningCurrentFileName = "learning-current.json"
	MemoryCurrentFileName   = "project-memory-current.json"
	maxLearningRecords      = 200
	maxLearningTextBytes    = 2 << 20
)

// SyncLearningRecord 保存完整的用户确认记录；修改和删除由全量快照体现。
type SyncLearningRecord struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	Question       string     `json:"question"`
	Answer         string     `json:"answer"`
	Correction     string     `json:"correction"`
	Score          *int       `json:"score"`
	NextStep       string     `json:"next_step"`
	ReviewAt       *time.Time `json:"review_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type currentMetadata struct {
	LearningRecords []SyncLearningRecord `json:"learning_records"`
	ProjectMemory   string               `json:"project_memory"`
}

type learningSnapshot struct {
	Version         int                  `json:"version"`
	SnapshotID      string               `json:"snapshot_id"`
	LearningRecords []SyncLearningRecord `json:"learning_records"`
}

type memorySnapshot struct {
	Version       int    `json:"version"`
	SnapshotID    string `json:"snapshot_id"`
	ProjectMemory string `json:"project_memory"`
}

func metadataID(records []SyncLearningRecord, memory string) (string, error) {
	raw, err := json.Marshal(currentMetadata{LearningRecords: records, ProjectMemory: memory})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

func validateCurrentMetadata(records []SyncLearningRecord, memory string) error {
	if len(records) > maxLearningRecords || !utf8.ValidString(memory) || utf8.RuneCountInString(memory) > 4000 {
		return errors.New("cloud-sync current metadata exceeds limit")
	}
	size := 0
	for _, v := range records {
		if v.ID == "" || v.Question == "" || (v.Score != nil && (*v.Score < 0 || *v.Score > 100)) || (v.ReviewAt != nil && v.ReviewAt.IsZero()) {
			return errors.New("cloud-sync learning record is invalid")
		}
		fields := []struct {
			text string
			max  int
		}{{v.Question, 4000}, {v.Answer, 12000}, {v.Correction, 8000}, {v.NextStep, 2000}}
		for _, field := range fields {
			if !utf8.ValidString(field.text) || utf8.RuneCountInString(field.text) > field.max {
				return errors.New("cloud-sync learning record text exceeds limit")
			}
		}
		size += len(v.ID) + len(v.ConversationID) + len(v.Question) + len(v.Answer) + len(v.Correction) + len(v.NextStep)
	}
	if size > maxLearningTextBytes {
		return errors.New("cloud-sync learning records exceed total limit")
	}
	return nil
}

// saveCurrentMetadata 只接受服务端明确声明的完整快照；空值清除旧内容。
// 两份文件带相同摘要，任一写入失败后不会将混合版本当作当前状态注入。
func saveCurrentMetadata(dir string, records []SyncLearningRecord, memory string) error {
	if records == nil {
		records = []SyncLearningRecord{}
	}
	if err := validateCurrentMetadata(records, memory); err != nil {
		return err
	}
	id, err := metadataID(records, memory)
	if err != nil {
		return err
	}
	learningRaw, err := json.MarshalIndent(learningSnapshot{Version: 1, SnapshotID: id, LearningRecords: records}, "", "  ")
	if err != nil {
		return err
	}
	memoryRaw, err := json.MarshalIndent(memorySnapshot{Version: 1, SnapshotID: id, ProjectMemory: memory}, "", "  ")
	if err != nil {
		return err
	}
	if len(learningRaw) > maxResponseBytes || len(memoryRaw) > maxResponseBytes {
		return errors.New("cloud-sync current snapshot exceeds limit")
	}
	if err := atomicWriteFile(filepath.Join(dir, LearningCurrentFileName), append(learningRaw, '\n'), 0o600); err != nil {
		return err
	}
	return atomicWriteFile(filepath.Join(dir, MemoryCurrentFileName), append(memoryRaw, '\n'), 0o600)
}

func readCurrentSnapshot(path string, value any) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxResponseBytes+1))
	if err != nil {
		return true, err
	}
	if len(raw) > maxResponseBytes {
		return true, errors.New("cloud-sync current snapshot exceeds limit")
	}
	return true, json.Unmarshal(raw, value)
}

func metadataText(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	marker := []rune("…（已截取）")
	return string(runes[:limit-len(marker)]) + string(marker)
}

// buildCurrentMetadataContext 的 known 区分旧服务未提供能力和当前快照暂不可核验。
// 已知快照为空或损坏时都不回退旧 handoff，避免恢复用户已删除的学习结论。
func buildCurrentMetadataContext(dir string) (context string, known bool) {
	var learning learningSnapshot
	var memory memorySnapshot
	learningFound, learningErr := readCurrentSnapshot(filepath.Join(dir, LearningCurrentFileName), &learning)
	memoryFound, memoryErr := readCurrentSnapshot(filepath.Join(dir, MemoryCurrentFileName), &memory)
	if !learningFound && !memoryFound {
		return "", false
	}
	unknown := "【云端当前资料暂不可核验】请先同步后再依据当前学习记录或项目记忆接续；不要从旧续聊摘要恢复已修改或删除的结论，也不要重放历史任务。"
	if !learningFound || !memoryFound || learningErr != nil || memoryErr != nil || learning.Version != 1 || memory.Version != 1 || learning.SnapshotID == "" || learning.SnapshotID != memory.SnapshotID {
		return unknown, true
	}
	if err := validateCurrentMetadata(learning.LearningRecords, memory.ProjectMemory); err != nil {
		return unknown, true
	}
	id, err := metadataID(learning.LearningRecords, memory.ProjectMemory)
	if err != nil || id != learning.SnapshotID {
		return unknown, true
	}
	return renderCurrentMetadataContext(learning, memory), true
}
