package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"crypto/subtle"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	projectLinkIDPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	projectLinkWorkspacePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,64}$`)
	projectLinkSessionPattern   = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,128}$`)
	projectLinkHexSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	projectLinkDrivePrefix      = regexp.MustCompile(`(?i)(^|[^a-zA-Z0-9])[a-z]:[\\/]`)
)

// AIProjectLinkDomainService 承载项目双端互通与 Sol 接力的全部纯领域规则与状态机不变量。
// 本服务不访问 HTTP、Redis 或磁盘，所有外部入口与测试均须遵守同一套规则。
type AIProjectLinkDomainService struct {
	ai              *AIDomainService
	allowedProjects []string
}

// NewAIProjectLinkDomainService 创建项目双端互通领域服务；未指定白名单时默认仅允许 yia-blog / yia-project。
func NewAIProjectLinkDomainService(ai *AIDomainService, allowedProjects ...string) *AIProjectLinkDomainService {
	projects := slices.Clone(allowedProjects)
	if len(projects) == 0 {
		projects = []string{"yia-blog", "yia-project"}
	}
	return &AIProjectLinkDomainService{ai: ai, allowedProjects: projects}
}

// AuthorizeOwner 复核现行管理员启用状态、系统所有者身份与密码版本。
func (s *AIProjectLinkDomainService) AuthorizeOwner(ctx context.Context, adminID uint64) (do.AIAccess, uint64, error) {
	if s == nil || s.ai == nil {
		return do.AIAccess{}, 0, common.PermissionErr
	}
	return s.ai.BridgeAccess(ctx, adminID)
}

// AuthorizeState 校验状态文件严格归属当前资料所有者。
func (s *AIProjectLinkDomainService) AuthorizeState(state *do.ProjectLinkState, access do.AIAccess) error {
	if s == nil || s.ai == nil || state == nil || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	return s.ai.PrivateWorkspace(access)
}

// VerifyBridgeAttachments 校验待引用附件严格归属当前资料所有者且仍在有效期内。
// 本方法为纯领域规则，不触碰磁盘，由 App 层在只读回调中编排调用。
func (s *AIProjectLinkDomainService) VerifyBridgeAttachments(
	st *do.AIBridgeState,
	access do.AIAccess,
	attachmentIDs []string,
	now time.Time,
) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	if s == nil || s.ai == nil || st == nil {
		return common.PermissionErr
	}
	if err := s.ai.AuthorizeBridge(st, access); err != nil {
		return err
	}
	if len(attachmentIDs) > consts.AIProjectLinkAttachmentMaxCount {
		return common.ParamErr
	}
	seen := make(map[string]bool, len(attachmentIDs))
	for _, attID := range attachmentIDs {
		if !isValidProjectLinkID(attID) || seen[attID] {
			return common.ParamErr
		}
		seen[attID] = true
		matched := false
		for _, att := range st.Attachments {
			if att.ID == attID && att.AdminID == access.AdminID && att.ExpiresAt.After(now) {
				matched = true
				break
			}
		}
		if !matched {
			return common.PermissionErr.WithMsg("附件不存在、无权使用或已过期。")
		}
	}
	return nil
}

func projectLinkSecretEqual(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func containsLocalPathPattern(value string) bool {
	if value == "" {
		return false
	}
	if strings.Contains(value, "..") || strings.Contains(value, "\\") || strings.Contains(value, "/") || strings.Contains(value, ":\\") || strings.Contains(value, ":/") || strings.HasPrefix(value, "~") {
		return true
	}
	return projectLinkDrivePrefix.MatchString(value)
}

func isValidProjectLinkID(id string) bool {
	return projectLinkIDPattern.MatchString(id)
}

func isValidWorkspaceID(id string) bool {
	return projectLinkWorkspacePattern.MatchString(id) && !containsLocalPathPattern(id)
}

func isValidNativeSessionID(id string) bool {
	return projectLinkSessionPattern.MatchString(id) && !containsLocalPathPattern(id)
}

func isValidAnchor(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 {
		return false
	}
	if strings.Contains(value, "..") || strings.Contains(value, "/") || strings.Contains(value, "\\") || projectLinkDrivePrefix.MatchString(value) {
		return false
	}
	// 拒绝暴露本机绝对路径或原始文件名后缀。
	lower := strings.ToLower(value)
	if strings.Contains(lower, ".jsonl") || strings.HasPrefix(value, "~") {
		return false
	}
	return true
}

func isValidWorkspaceLabel(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 80 {
		return false
	}
	return !containsLocalPathPattern(label)
}

func isValidEngine(engine string) bool {
	switch engine {
	case consts.AIProjectLinkEngineSol, consts.AIProjectLinkEngineCC, consts.AIProjectLinkEngineNeon:
		return true
	default:
		return false
	}
}

func isValidProtocol(protocol string) bool {
	switch protocol {
	case consts.AIProjectLinkProtocolAppServer, consts.AIProjectLinkProtocolStreamJSON, consts.AIProjectLinkProtocolACP:
		return true
	default:
		return false
	}
}

func isValidWriterState(state string) bool {
	switch state {
	case consts.AIProjectLinkWriterIdle,
		consts.AIProjectLinkWriterRunning,
		consts.AIProjectLinkWriterStopping,
		consts.AIProjectLinkWriterHandedOff,
		consts.AIProjectLinkWriterUncertain,
		consts.AIProjectLinkWriterOffline:
		return true
	default:
		return false
	}
}

func isValidTriggerReason(reason string) bool {
	switch reason {
	case consts.AIProjectLinkTriggerEngineUnavailable,
		consts.AIProjectLinkTriggerExplicitFailure,
		consts.AIProjectLinkTriggerUserManual,
		consts.AIProjectLinkTriggerUncertainResolved:
		return true
	default:
		return false
	}
}

func (s *AIProjectLinkDomainService) isAllowedProject(projectID string) bool {
	if containsLocalPathPattern(projectID) {
		return false
	}
	return slices.Contains(s.allowedProjects, projectID)
}

func findLinkIndex(state *do.ProjectLinkState, linkID string) int {
	for i := range state.Links {
		if state.Links[i].LinkID == linkID {
			return i
		}
	}
	return -1
}

func findInputIndex(state *do.ProjectLinkState, linkID, requestID string) int {
	for i := range state.Inputs {
		if state.Inputs[i].LinkID == linkID && state.Inputs[i].RequestID == requestID {
			return i
		}
	}
	return -1
}

func findActiveHandoffIndex(state *do.ProjectLinkState, linkID string) int {
	for i := range state.Handoffs {
		h := &state.Handoffs[i]
		if h.LinkID != linkID {
			continue
		}
		if h.Stage == consts.AIProjectLinkHandoffRequested ||
			h.Stage == consts.AIProjectLinkHandoffAwaitingStopAck ||
			h.Stage == consts.AIProjectLinkHandoffStopConfirmed ||
			h.Stage == consts.AIProjectLinkHandoffWaitingSol {
			return i
		}
	}
	return -1
}

func firstUnreviewedUncertainInputID(state *do.ProjectLinkState, linkID string) string {
	for _, input := range state.Inputs {
		if input.LinkID == linkID && input.Status == consts.AIProjectLinkInputUncertain && input.ReviewedAt == nil {
			return input.RequestID
		}
	}
	return ""
}

// Expire 执行约束 A：claimed 或 running 状态一旦超过 LeaseUntil，立即转入 uncertain 并阻塞同 LinkID 后续任务；
// 严禁自动重置为 queued 重放，必须等待本机核对或所有者显式 review。
func (s *AIProjectLinkDomainService) Expire(state *do.ProjectLinkState, now time.Time) {
	if state == nil {
		return
	}
	for i := range state.Inputs {
		input := &state.Inputs[i]
		if input.Status != consts.AIProjectLinkInputClaimed && input.Status != consts.AIProjectLinkInputRunning {
			continue
		}
		if input.LeaseUntil.After(now) {
			continue
		}
		input.Status = consts.AIProjectLinkInputUncertain
		input.Lease = ""
		input.Message = "执行租约已超时，执行结果待核对；严禁自动重放，请先核对本地状态或由所有者确认。"
		input.UpdatedAt = now
		if idx := findLinkIndex(state, input.LinkID); idx >= 0 {
			link := &state.Links[idx]
			if input.SwitchEpoch == link.SwitchEpoch {
				link.WriterState = consts.AIProjectLinkWriterUncertain
				link.UpdatedAt = now
			}
		}
	}
}
func ensureInputCapacity(state *do.ProjectLinkState) error {
	if len(state.Inputs) < consts.AIProjectLinkMaxInputs {
		return nil
	}
	for i, input := range state.Inputs {
		if input.Status == consts.AIProjectLinkInputCompleted ||
			input.Status == consts.AIProjectLinkInputFailed ||
			input.Status == consts.AIProjectLinkInputCancelled ||
			input.Status == consts.AIProjectLinkInputStaleArchived {
			state.Inputs = append(state.Inputs[:i], state.Inputs[i+1:]...)
			return nil
		}
	}
	return common.ParamErr.WithMsg("输入记录已达容量上限，请先清理待处理或待核对任务。")
}

func pruneOldestUnreferencedLedger(state *do.ProjectLinkState) {
	pinned := make(map[string]bool)
	for _, h := range state.Handoffs {
		if h.LedgerID != "" {
			pinned[h.LedgerID] = true
		}
	}
	latestByLink := make(map[string]do.SessionLedger)
	for _, l := range state.Ledgers {
		cur, ok := latestByLink[l.LinkID]
		if !ok || l.LedgerSeq > cur.LedgerSeq {
			latestByLink[l.LinkID] = l
		}
	}
	for _, l := range latestByLink {
		pinned[l.LedgerID] = true
	}
	for i, l := range state.Ledgers {
		if !pinned[l.LedgerID] {
			state.Ledgers = append(state.Ledgers[:i], state.Ledgers[i+1:]...)
			return
		}
	}
	if len(state.Ledgers) > 0 {
		state.Ledgers = state.Ledgers[1:]
	}
}
