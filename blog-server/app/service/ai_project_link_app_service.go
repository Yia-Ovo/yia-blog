package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// errProjectLinkBridgeReadOnly 用于在只读复用 AIBridgeRepo 验证设备凭据或附件归属时提前中止写回，
// 保证任何情况下都不会改写旧 AIBridgeState 文件。
var errProjectLinkBridgeReadOnly = errors.New("project link read-only bridge check completed")

// ---- Admin 用例命令（不耦合 api/dto） ----

type AIProjectLinkListCommand struct {
	AdminID uint64
}

type AIProjectLinkDetailCommand struct {
	AdminID uint64
	LinkID  string
}

type AIProjectLinkAdminDisableCommand struct {
	AdminID uint64
	LinkID  string
}

type AIProjectLinkAdminDeleteCommand struct {
	AdminID uint64
	LinkID  string
}

type AIProjectLinkSendCommand struct {
	AdminID       uint64
	LinkID        string
	RequestID     string
	Content       string
	AttachmentIDs []string
}

type AIProjectLinkReviewCommand struct {
	AdminID   uint64
	LinkID    string
	RequestID string
}

type AIProjectLinkHandoffSolCommand struct {
	AdminID            uint64
	LinkID             string
	TriggerReason      string
	TargetSolSessionID string
}

// ---- Device 用例命令（复用既有设备 Bearer Token 只读鉴权） ----

type AIProjectLinkRegisterCommand struct {
	Token            string
	LinkID           string
	ProjectID        string
	WorkspaceID      string
	WorkspaceLabel   string
	Engine           string
	NativeSessionID  string
	InstanceID       string
	AllowSolFallback *bool
	Capabilities     do.ProjectLinkCapabilities
	HistoryAnchor    string
}

type AIProjectLinkDeviceDisableCommand struct {
	Token      string
	LinkID     string
	InstanceID string
}

type AIProjectLinkHeartbeatCommand struct {
	Token        string
	LinkID       string
	InstanceID   string
	SwitchEpoch  uint64
	WriterState  string
	Capabilities *do.ProjectLinkCapabilities
}

type AIProjectLinkMirrorInputCommand struct {
	Token       string
	LinkID      string
	RequestID   string
	InstanceID  string
	SwitchEpoch uint64
	Content     string
	Status      string
	TurnID      string
	Answer      string
	Message     string
}

type AIProjectLinkClaimCommand struct {
	Token       string
	LinkID      string
	InstanceID  string
	SwitchEpoch uint64
}

type AIProjectLinkReportCommand struct {
	Token       string
	LinkID      string
	RequestID   string
	InstanceID  string
	SwitchEpoch uint64
	Lease       string
	Phase       string
	TurnID      string
	Answer      string
	Message     string
}

type AIProjectLinkLedgerCommand struct {
	Token      string
	InstanceID string
	Ledger     do.SessionLedger
}

type AIProjectLinkAckStopCommand struct {
	Token       string
	HandoffID   string
	InstanceID  string
	LedgerID    string
	SolReady    bool
	ToSessionID string
}

// ---- App 编排结果（返回领域对象，由 API Handler 显式转换为 DTO） ----

type AIProjectLinkReportResult struct {
	Input         do.ProjectLinkInput
	StaleArchived bool
}

type AIProjectLinkAckStopResult struct {
	Handoff do.ProjectLinkHandoff
	Link    do.ProjectLink
}

// AIProjectLinkAppService 编排项目双端互通与 Sol 接力用例：
// 负责存储事务调度、随机 ID/租约签发、以及对既有设备凭据的只读鉴权复用；
// 所有领域权限与状态机不变量全部下沉至 domain/service。
type AIProjectLinkAppService struct {
	domain          *domainservice.AIProjectLinkDomainService
	aiDomain        *domainservice.AIDomainService
	repo            repo.AIProjectLinkRepo
	bridgeRepo      repo.AIBridgeRepo
	realtime        repo.AIProjectLinkRealtimeHub
	realtimeRecheck atomic.Int64
	enabled         bool
	now             func() time.Time
}

func NewAIProjectLinkAppService(
	domain *domainservice.AIProjectLinkDomainService,
	aiDomain *domainservice.AIDomainService,
	linkRepo repo.AIProjectLinkRepo,
	bridgeRepo repo.AIBridgeRepo,
	enabled bool,
) *AIProjectLinkAppService {
	return &AIProjectLinkAppService{
		domain:     domain,
		aiDomain:   aiDomain,
		repo:       linkRepo,
		bridgeRepo: bridgeRepo,
		enabled:    enabled,
		now:        time.Now,
	}
}

// ConfigureClock 允许测试注入确定性时钟，默认使用 time.Now。
func (s *AIProjectLinkAppService) ConfigureClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

func (s *AIProjectLinkAppService) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func projectLinkRandomToken(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

func projectLinkSHA256(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func parseDeviceBearerToken(token string) (uint64, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 200 || parts[1] == "" || parts[2] == "" {
		return 0, "", common.PermissionErr
	}
	adminID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil || adminID == 0 {
		return 0, "", common.PermissionErr
	}
	return adminID, parts[1], nil
}

func projectLinkStorageError(err error) error {
	if err == nil {
		return nil
	}
	if errno, ok := err.(common.Errno); ok {
		return errno
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return common.Errno{Code: 504, Msg: "请求处理超时，请稍后重试。"}
	}
	return common.ServerErr.WithMsg("项目互通状态存储暂时不可用。")
}

func (s *AIProjectLinkAppService) authorizeOwner(ctx context.Context, adminID uint64) (do.AIAccess, uint64, error) {
	if !s.enabled || s.domain == nil || s.repo == nil {
		return do.AIAccess{}, 0, common.ServerErr.WithMsg("项目双端互通尚未配置。")
	}
	return s.domain.AuthorizeOwner(ctx, adminID)
}

// authenticateDevice 只读复用既有 AIBridgeDevice 凭据校验，绝不改写 AIBridgeState 文件。
func (s *AIProjectLinkAppService) authenticateDevice(ctx context.Context, token string) (do.AIAccess, string, error) {
	if !s.enabled || s.domain == nil || s.aiDomain == nil || s.repo == nil || s.bridgeRepo == nil {
		return do.AIAccess{}, "", common.ServerErr.WithMsg("项目双端互通设备鉴权尚未配置。")
	}
	adminID, deviceID, err := parseDeviceBearerToken(token)
	if err != nil {
		return do.AIAccess{}, "", err
	}
	access, tokenVersion, err := s.domain.AuthorizeOwner(ctx, adminID)
	if err != nil {
		return do.AIAccess{}, "", err
	}
	tokenHash := projectLinkSHA256(token)
	err = s.bridgeRepo.Update(ctx, adminID, func(st *do.AIBridgeState) error {
		if authErr := s.aiDomain.AuthenticateBridge(st, access, deviceID, tokenHash, tokenVersion); authErr != nil {
			return authErr
		}
		return errProjectLinkBridgeReadOnly
	})
	if errors.Is(err, errProjectLinkBridgeReadOnly) {
		return access, deviceID, nil
	}
	return do.AIAccess{}, "", projectLinkStorageError(err)
}

// verifyAttachmentOwnership 仅负责只读仓储调度，把附件归属与有效期领域规则委托给 Domain 层，不改写旧 AIBridgeState。
func (s *AIProjectLinkAppService) verifyAttachmentOwnership(ctx context.Context, access do.AIAccess, attachmentIDs []string, now time.Time) error {
	if len(attachmentIDs) == 0 {
		return nil
	}
	if s.bridgeRepo == nil || s.domain == nil {
		return common.PermissionErr.WithMsg("附件校验尚未配置。")
	}
	err := s.bridgeRepo.Update(ctx, access.AdminID, func(st *do.AIBridgeState) error {
		if verifyErr := s.domain.VerifyBridgeAttachments(st, access, attachmentIDs, now); verifyErr != nil {
			return verifyErr
		}
		return errProjectLinkBridgeReadOnly
	})
	if errors.Is(err, errProjectLinkBridgeReadOnly) {
		return nil
	}
	return projectLinkStorageError(err)
}

// ---- Admin 端用例 ----

func (s *AIProjectLinkAppService) ListLinks(ctx context.Context, cmd AIProjectLinkListCommand) ([]do.ProjectLink, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	var links []do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		result, e := s.domain.ListLinks(st, access, now)
		if e != nil {
			return e
		}
		links = result
		return nil
	})
	return links, projectLinkStorageError(err)
}

func (s *AIProjectLinkAppService) GetLinkDetail(ctx context.Context, cmd AIProjectLinkDetailCommand) (*do.ProjectLinkDetail, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	var detail *do.ProjectLinkDetail
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		result, e := s.domain.GetLinkDetail(st, access, cmd.LinkID, now)
		if e != nil {
			return e
		}
		detail = result
		return nil
	})
	return detail, projectLinkStorageError(err)
}

func (s *AIProjectLinkAppService) DisableLinkByAdmin(ctx context.Context, cmd AIProjectLinkAdminDisableCommand) (*do.ProjectLink, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.DisableLinkByAdmin(st, access, cmd.LinkID, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtimeDisabled(result)
	return &result, nil
}

func (s *AIProjectLinkAppService) DeleteLinkByAdmin(ctx context.Context, cmd AIProjectLinkAdminDeleteCommand) error {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return err
	}
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		return s.domain.DeleteLinkByAdmin(st, access, cmd.LinkID, now)
	})
	return projectLinkStorageError(err)
}

func (s *AIProjectLinkAppService) SendMobileInput(ctx context.Context, cmd AIProjectLinkSendCommand) (*do.ProjectLinkInput, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	now := s.currentTime()
	if err := s.verifyAttachmentOwnership(ctx, access, cmd.AttachmentIDs, now); err != nil {
		return nil, err
	}
	var result do.ProjectLinkInput
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, _, e := s.domain.SendMobileInput(st, access, cmd.LinkID, cmd.RequestID, cmd.Content, cmd.AttachmentIDs, now)
		if e != nil {
			return e
		}
		result = *input
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.LinkID, result.SwitchEpoch, "input_queued", result.RequestID, "", "", true)
	return &result, nil
}

func (s *AIProjectLinkAppService) ReviewUncertainInput(ctx context.Context, cmd AIProjectLinkReviewCommand) (*do.ProjectLinkInput, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLinkInput
	var linkEpoch uint64
	var linkWriterState string
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, e := s.domain.ReviewUncertainInput(st, access, cmd.LinkID, cmd.RequestID, now)
		if e != nil {
			return e
		}
		result = *input
		for _, item := range st.Links {
			if item.LinkID == result.LinkID {
				linkEpoch = item.SwitchEpoch
				linkWriterState = item.WriterState
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	if linkWriterState != "" {
		s.notifyRealtime(access.AdminID, result.LinkID, linkEpoch, "writer_state", result.RequestID, linkWriterState, "", true)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) RequestHandoffToSol(ctx context.Context, cmd AIProjectLinkHandoffSolCommand) (*do.ProjectLinkHandoff, error) {
	access, _, err := s.authorizeOwner(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	handoffID, err := projectLinkRandomToken("ho_")
	if err != nil {
		return nil, common.ServerErr
	}
	var result do.ProjectLinkHandoff
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		handoff, e := s.domain.RequestHandoffToSol(st, access, handoffID, do.ProjectLinkHandoffRequestParams{
			LinkID:             cmd.LinkID,
			TriggerReason:      cmd.TriggerReason,
			TargetSolSessionID: cmd.TargetSolSessionID,
		}, now)
		if e != nil {
			return e
		}
		result = *handoff
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.LinkID, result.FromEpoch, "handoff_requested", "", "", result.Stage, true, result)
	s.notifyRealtime(access.AdminID, result.LinkID, result.FromEpoch, "handoff_stage", "", "", result.Stage, false, result)
	return &result, nil
}

// ---- Device 端用例 ----

func (s *AIProjectLinkAppService) RegisterLink(ctx context.Context, cmd AIProjectLinkRegisterCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	generatedLinkID, err := projectLinkRandomToken("lnk_")
	if err != nil {
		return nil, common.ServerErr
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.RegisterLink(st, access, deviceID, generatedLinkID, do.ProjectLinkRegisterParams{
			LinkID:           cmd.LinkID,
			ProjectID:        cmd.ProjectID,
			WorkspaceID:      cmd.WorkspaceID,
			WorkspaceLabel:   cmd.WorkspaceLabel,
			Engine:           cmd.Engine,
			NativeSessionID:  cmd.NativeSessionID,
			InstanceID:       cmd.InstanceID,
			AllowSolFallback: cmd.AllowSolFallback,
			Capabilities:     cmd.Capabilities,
			HistoryAnchor:    cmd.HistoryAnchor,
		}, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) DisableLinkByDevice(ctx context.Context, cmd AIProjectLinkDeviceDisableCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.DisableLinkByDevice(st, access, deviceID, cmd.LinkID, cmd.InstanceID, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtimeDisabled(result)
	return &result, nil
}

func (s *AIProjectLinkAppService) Heartbeat(ctx context.Context, cmd AIProjectLinkHeartbeatCommand) (*do.ProjectLink, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLink
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		link, e := s.domain.Heartbeat(st, access, deviceID, do.ProjectLinkHeartbeatParams{
			LinkID:       cmd.LinkID,
			InstanceID:   cmd.InstanceID,
			SwitchEpoch:  cmd.SwitchEpoch,
			WriterState:  cmd.WriterState,
			Capabilities: cmd.Capabilities,
		}, now)
		if e != nil {
			return e
		}
		result = *link
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.LinkID, result.SwitchEpoch, "writer_state", "", result.WriterState, "", false)
	return &result, nil
}

func (s *AIProjectLinkAppService) MirrorTerminalInput(ctx context.Context, cmd AIProjectLinkMirrorInputCommand) (*do.ProjectLinkInput, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLinkInput
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, e := s.domain.MirrorTerminalInput(st, access, deviceID, do.ProjectLinkMirrorInputParams{
			LinkID:      cmd.LinkID,
			RequestID:   cmd.RequestID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
			Content:     cmd.Content,
			Status:      cmd.Status,
			TurnID:      cmd.TurnID,
			Answer:      cmd.Answer,
			Message:     cmd.Message,
		}, now)
		if e != nil {
			return e
		}
		result = *input
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) ClaimInput(ctx context.Context, cmd AIProjectLinkClaimCommand) (*do.ProjectLinkInput, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	lease, err := projectLinkRandomToken("lse_")
	if err != nil {
		return nil, common.ServerErr
	}
	var result *do.ProjectLinkInput
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, e := s.domain.ClaimInput(st, access, deviceID, do.ProjectLinkClaimParams{
			LinkID:      cmd.LinkID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
		}, lease, now)
		if e != nil {
			return e
		}
		if input != nil {
			copied := *input
			result = &copied
		}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return result, nil
}

func (s *AIProjectLinkAppService) ReportInput(ctx context.Context, cmd AIProjectLinkReportCommand) (*AIProjectLinkReportResult, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result AIProjectLinkReportResult
	var writerState string
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, stale, e := s.domain.ReportInput(st, access, deviceID, do.ProjectLinkReportParams{
			LinkID:      cmd.LinkID,
			RequestID:   cmd.RequestID,
			InstanceID:  cmd.InstanceID,
			SwitchEpoch: cmd.SwitchEpoch,
			Lease:       cmd.Lease,
			Phase:       cmd.Phase,
			TurnID:      cmd.TurnID,
			Answer:      cmd.Answer,
			Message:     cmd.Message,
		}, now)
		if e != nil {
			return e
		}
		result = AIProjectLinkReportResult{Input: *input, StaleArchived: stale}
		if !stale {
			detail, e := s.domain.GetLinkDetail(st, access, input.LinkID, now)
			if e != nil {
				return e
			}
			writerState = detail.Link.WriterState
		}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	if !result.StaleArchived {
		s.notifyRealtime(access.AdminID, result.Input.LinkID, result.Input.SwitchEpoch, "writer_state", result.Input.RequestID, writerState, "", false)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) UploadLedger(ctx context.Context, cmd AIProjectLinkLedgerCommand) (*do.SessionLedger, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.SessionLedger
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		ledger, e := s.domain.UploadLedger(st, access, deviceID, cmd.InstanceID, cmd.Ledger, now)
		if e != nil {
			return e
		}
		result = *ledger
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}

func (s *AIProjectLinkAppService) AckStopHandoff(ctx context.Context, cmd AIProjectLinkAckStopCommand) (*AIProjectLinkAckStopResult, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result AIProjectLinkAckStopResult
	now := s.currentTime()
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		handoff, link, e := s.domain.AckStopHandoff(st, access, deviceID, do.ProjectLinkAckStopParams{
			HandoffID:   cmd.HandoffID,
			InstanceID:  cmd.InstanceID,
			LedgerID:    cmd.LedgerID,
			SolReady:    cmd.SolReady,
			ToSessionID: cmd.ToSessionID,
		}, now)
		if e != nil {
			return e
		}
		result = AIProjectLinkAckStopResult{Handoff: *handoff, Link: *link}
		return nil
	})
	if err != nil {
		return nil, projectLinkStorageError(err)
	}
	s.notifyRealtime(access.AdminID, result.Link.LinkID, result.Link.SwitchEpoch, "handoff_stage", "", result.Link.WriterState, result.Handoff.Stage, false, result.Handoff)
	if s.realtime != nil && result.Link.SwitchEpoch != result.Handoff.FromEpoch {
		s.realtime.DisconnectDevice(access.AdminID, result.Link.LinkID, result.Handoff.FromEpoch)
	}
	return &result, nil
}
