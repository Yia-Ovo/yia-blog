package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	AIStudySummaryMaxRunes  = do.AIStudySummaryMaxRunes
	AIStudyProgressMaxRunes = do.AIStudyProgressMaxRunes
	AIStudyPendingMaxRunes  = do.AIStudyPendingMaxRunes
	AIStudyArchiveMaxBytes  = do.AIStudyArchiveMaxBytes
	AIStudyRecentMaxTurns   = do.AIStudyRecentMaxTurns
)

// AIStudyMemoryDomainService 只处理训练记忆的归属、边界和版本规则，不执行模型或磁盘操作。
type AIStudyMemoryDomainService struct{ allowedProjects []string }

func NewAIStudyMemoryDomainService(allowedProjects ...string) *AIStudyMemoryDomainService {
	if len(allowedProjects) == 0 {
		allowedProjects = []string{"yia-blog"}
	}
	return &AIStudyMemoryDomainService{allowedProjects: slices.Clone(allowedProjects)}
}

var studyTopicPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ResolveStudyKey 将服务端核验的项目和训练主题映射成稳定身份，不使用临时 Link 作为记忆键。
func (s *AIStudyMemoryDomainService) ResolveStudyKey(access do.AIAccess, projectID, topic string) (string, error) {
	if s == nil || access.AdminID == 0 || !access.PrivateKnowledge || !slices.Contains(s.allowedProjects, projectID) {
		return "", common.PermissionErr
	}
	if topic == "" {
		topic = "gx-police-ai-exam"
	}
	if project, suffix, found := strings.Cut(topic, ":"); found {
		if project != projectID {
			return "", common.ParamErr.WithMsg("训练主题所属项目不同。")
		}
		topic = suffix
	}
	if !studyTopicPattern.MatchString(projectID) || !studyTopicPattern.MatchString(topic) {
		return "", common.ParamErr.WithMsg("训练主题无效。")
	}
	return projectID + ":" + topic, nil
}

// IsMemoryCommand 仅识别当前用户的完整独立口令；带附件的消息仍按普通消息处理。
func (s *AIStudyMemoryDomainService) IsMemoryCommand(content string, hasAttachments bool) bool {
	return !hasAttachments && strings.TrimSpace(content) == "长期记忆化"
}

// Authorize 复核已由账号入口计算的私人资料权限和这份状态的归属。
func (s *AIStudyMemoryDomainService) Authorize(st *do.AIStudyMemory, access do.AIAccess) error {
	if s == nil || st == nil || access.AdminID == 0 || !access.PrivateKnowledge || st.AdminID != access.AdminID {
		return common.PermissionErr
	}
	key, err := s.ResolveStudyKey(access, st.ProjectID, st.StudyID)
	if err != nil {
		return err
	}
	if key != st.StudyID || (st.OriginLinkID != "" && !isValidProjectLinkID(st.OriginLinkID)) {
		return common.ParamErr.WithMsg("训练来源无效。")
	}
	return nil
}

// SavedSource 已保存快照可在原关联清理后继续读取，零版本不授予新的来源权限。
func (s *AIStudyMemoryDomainService) SavedSource(st *do.AIStudyMemory, access do.AIAccess) (bool, error) {
	if err := s.Authorize(st, access); err != nil {
		return false, err
	}
	return st.Revision > 0, nil
}

func studyMemoryClone(st *do.AIStudyMemory) *do.AIStudyMemory {
	result := *st
	result.RecentTurns = slices.Clone(st.RecentTurns)
	result.Archive = ""
	result.ArchiveOnlyTurns = nil
	return &result
}

func studyTextValid(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit
}

func studyConflict(message string) error { return common.Errno{Code: 409, Msg: message} }

// Save 保存完整用户快照；相同口令请求不重复增长版本，旧版本不能覆盖手机的新训练状态。
func (s *AIStudyMemoryDomainService) Save(st *do.AIStudyMemory, access do.AIAccess, requestID string, expectedRevision uint64, summary, progress, pending, archive string, now time.Time) (*do.AIStudyMemory, error) {
	if err := s.Authorize(st, access); err != nil {
		return nil, err
	}
	if !isValidProjectLinkID(st.OriginLinkID) {
		return nil, common.ParamErr.WithMsg("请先绑定已核验的训练来源。")
	}
	summary, progress, pending = strings.TrimSpace(summary), strings.TrimSpace(progress), strings.TrimSpace(pending)
	if !aiIDPattern.MatchString(requestID) || now.IsZero() || !studyTextValid(summary, AIStudySummaryMaxRunes) || !studyTextValid(progress, AIStudyProgressMaxRunes) || !studyTextValid(pending, AIStudyPendingMaxRunes) || !utf8.ValidString(archive) || len(archive) > AIStudyArchiveMaxBytes || strings.TrimSpace(archive) == "" {
		return nil, common.ParamErr.WithMsg("训练记忆无效或超出保存上限；完整归档不会被截断。")
	}
	archiveDigest := sha256.Sum256([]byte(archive))
	archiveHash := hex.EncodeToString(archiveDigest[:])
	canonical, _ := json.Marshal(struct{ Summary, Progress, Pending, ArchiveHash string }{summary, progress, pending, archiveHash})
	digest := sha256.Sum256(canonical)
	requestHash := hex.EncodeToString(digest[:])
	if st.LastSaveRequestID == requestID {
		if st.LastSaveHash != requestHash {
			return nil, studyConflict("重复保存请求的内容不同。")
		}
		return studyMemoryClone(st), nil
	}
	if st.Revision != expectedRevision {
		return nil, studyConflict("训练状态已有新版本，请读取最新状态后再保存。")
	}
	if st.Revision == math.MaxUint64 {
		return nil, studyConflict("训练版本已达上限。")
	}
	st.Revision++
	st.Summary, st.Progress, st.PendingQuestion = summary, progress, pending
	st.ArchiveSHA256, st.Archive = archiveHash, archive
	st.LastSaveRequestID, st.LastSaveHash = requestID, requestHash
	st.UpdatedAt = now.UTC()
	return studyMemoryClone(st), nil
}

// AppendTurn 只追加完整已完成问答；旧问答的全量归档由仓储保存，当前上下文保持七组。
func (s *AIStudyMemoryDomainService) AppendTurn(st *do.AIStudyMemory, access do.AIAccess, turn do.AIStudyTurn) error {
	if err := s.Authorize(st, access); err != nil {
		return err
	}
	if !isValidProjectLinkID(st.OriginLinkID) {
		return common.ParamErr.WithMsg("请先绑定已核验的训练来源。")
	}
	if st.Revision == 0 {
		return common.ParamErr.WithMsg("请先保存训练记忆。")
	}
	if !validStudyTurn(turn) {
		return common.ParamErr.WithMsg("训练问答无效或超出保存上限。")
	}
	for _, old := range st.RecentTurns {
		if old.RequestID == turn.RequestID {
			if old.ConversationID != turn.ConversationID || old.Question != turn.Question || old.Answer != turn.Answer {
				return studyConflict("重复训练问答的内容不同。")
			}
			return nil
		}
	}
	if st.Revision == math.MaxUint64 {
		return studyConflict("训练版本已达上限。")
	}
	turn.CompletedAt = turn.CompletedAt.UTC()
	st.RecentTurns = append(slices.Clone(st.RecentTurns), turn)
	if len(st.RecentTurns) > AIStudyRecentMaxTurns {
		st.RecentTurns = slices.Clone(st.RecentTurns[len(st.RecentTurns)-AIStudyRecentMaxTurns:])
	}
	st.Revision++
	st.PendingQuestion = studyTurnCheckpoint(turn)
	if turn.CompletedAt.After(st.UpdatedAt) {
		st.UpdatedAt = turn.CompletedAt
	}
	return nil
}
