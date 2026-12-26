package do

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// 训练记忆的数据契约同时约束领域输入与持久快照，保留完整问答和原档的容量边界。
const (
	AIStudySummaryMaxRunes  = 4000
	AIStudyProgressMaxRunes = 2000
	AIStudyPendingMaxRunes  = 12000
	AIStudyArchiveMaxBytes  = 4 << 20
	AIStudyRecentMaxTurns   = 7
)

var (
	aiStudyStorageID      = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	aiStudyStorageNative  = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,128}$`)
	aiStudyStorageHash    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	aiStudyStorageKeyPart = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// ValidAIStudyStorageConversationID 校验云端或原生会话标识的数据格式，保留原生来源身份。
func ValidAIStudyStorageConversationID(id string) bool {
	return aiStudyStorageNative.MatchString(id) && !strings.Contains(id, "..")
}

func aiStudyStorageTextValid(text string, maximum int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= maximum
}

// ValidAIStudyStorageTurn 校验完整已完成问答的格式与容量，访问资格由领域服务校验。
func ValidAIStudyStorageTurn(turn AIStudyTurn) bool {
	return aiStudyStorageID.MatchString(turn.RequestID) && ValidAIStudyStorageConversationID(turn.ConversationID) && !turn.CompletedAt.IsZero() && strings.TrimSpace(turn.Question) != "" && strings.TrimSpace(turn.Answer) != "" && aiStudyStorageTextValid(turn.Question, 4000) && aiStudyStorageTextValid(turn.Answer, 12000)
}

// ValidateAIStudyMemoryStorage 校验快照数据结构与容量；归属授权和版本流转由领域服务执行。
func ValidateAIStudyMemoryStorage(state *AIStudyMemory) error {
	if state == nil {
		return errors.New("study metadata is missing")
	}
	projectID, topic, found := strings.Cut(state.StudyID, ":")
	if state.AdminID == 0 || !found || !aiStudyStorageKeyPart.MatchString(projectID) || !aiStudyStorageKeyPart.MatchString(topic) || state.ProjectID != projectID || (state.OriginLinkID != "" && !aiStudyStorageID.MatchString(state.OriginLinkID)) || len(state.RecentTurns) > AIStudyRecentMaxTurns {
		return errors.New("invalid study metadata identity or size")
	}
	if !aiStudyStorageTextValid(state.Summary, AIStudySummaryMaxRunes) || !aiStudyStorageTextValid(state.Progress, AIStudyProgressMaxRunes) || !aiStudyStorageTextValid(state.PendingQuestion, AIStudyPendingMaxRunes) {
		return errors.New("invalid study metadata text")
	}
	if state.Revision > 0 && (state.UpdatedAt.IsZero() || !aiStudyStorageID.MatchString(state.OriginLinkID) || !aiStudyStorageHash.MatchString(state.ArchiveSHA256) || !aiStudyStorageID.MatchString(state.LastSaveRequestID) || !aiStudyStorageHash.MatchString(state.LastSaveHash)) {
		return errors.New("invalid persisted study metadata")
	}
	seen := make(map[string]bool, len(state.RecentTurns))
	for _, turn := range state.RecentTurns {
		if seen[turn.RequestID] || !ValidAIStudyStorageTurn(turn) {
			return errors.New("invalid study turn metadata")
		}
		seen[turn.RequestID] = true
	}
	return nil
}
