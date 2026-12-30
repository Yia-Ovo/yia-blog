package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// AIBridgeSendCommand 封装原聊天接续发送参数；AdminID 来自鉴权上下文，不直接依赖 HTTP DTO。
type AIBridgeSendCommand struct {
	AdminID                      uint64
	RequestID, ThreadID, Content string
	AttachmentIDs                []string
	WebSearch                    *bool
}

// AIBridgeClaimCommand 不依赖HTTP DTO，旧设备沿用原合同。
type AIBridgeClaimCommand struct {
	SupportsAttachments, ConcurrentJobs bool
	ActiveJobs                          []do.AIBridgeHeldJob
	SkipThreadIDs                       []string
}

type AIBridgeReportCommand struct{ ID, Lease, Phase, TurnID, Message string }

func (s *AIAppService) ConfigureBridge(r repo.AIBridgeRepo) { s.bridge = r }

func bridgeRandom() (string, error) {
	var b [24]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}

func bridgeHash(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:]) }

// bridgeOwner 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) bridgeOwner(ctx context.Context, id uint64) (do.AIAccess, uint64, error) {
	usecases := s.bridgeUseCases()
	return usecases.bridgeOwner(ctx, id)
}

// Bridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) Bridge(ctx context.Context, id uint64) (*appresult.AIBridgeView, error) {
	usecases := s.bridgeUseCases()
	return usecases.Bridge(ctx, id)
}

// PairBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) PairBridge(ctx context.Context, id uint64) (*appresult.AIBridgePair, error) {
	usecases := s.bridgeUseCases()
	return usecases.PairBridge(ctx, id)
}

// RevokeBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) RevokeBridge(ctx context.Context, id uint64) error {
	usecases := s.bridgeUseCases()
	return usecases.RevokeBridge(ctx, id)
}

func bridgeCredentialID(value string, parts int) (uint64, []string, error) {
	v := strings.Split(value, ".")
	if len(v) != parts || len(value) > 200 {
		return 0, nil, common.PermissionErr
	}
	id, err := strconv.ParseUint(v[0], 10, 64)
	if err != nil || id == 0 {
		return 0, nil, common.PermissionErr
	}
	return id, v, nil
}

// RegisterBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) RegisterBridge(ctx context.Context, code string, name string) (*appresult.AIBridgeRegistration, error) {
	usecases := s.bridgeUseCases()
	return usecases.RegisterBridge(ctx, code, name)
}

// bridgeDevice 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) bridgeDevice(ctx context.Context, token string, change func(*do.AIBridgeState, do.AIAccess) error) error {
	usecases := s.bridgeUseCases()
	return usecases.bridgeDevice(ctx, token, change)
}

// BridgeHeartbeat 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) BridgeHeartbeat(ctx context.Context, token string, supportsAttachments ...bool) error {
	usecases := s.bridgeUseCases()
	return usecases.BridgeHeartbeat(ctx, token, supportsAttachments...)
}

// SyncBridgeThread 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) SyncBridgeThread(ctx context.Context, token string, value do.AIImportedThread) error {
	usecases := s.bridgeUseCases()
	return usecases.SyncBridgeThread(ctx, token, value)
}

// SyncBridgeCatalog 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) SyncBridgeCatalog(ctx context.Context, token string, entries []do.AIImportCatalogEntry, observedAt time.Time) error {
	usecases := s.bridgeUseCases()
	return usecases.SyncBridgeCatalog(ctx, token, entries, observedAt)
}

// SendBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) SendBridge(ctx context.Context, id uint64, requestID string, threadID string, content string, attachmentIDs ...[]string) (*appresult.AIBridgeJob, error) {
	usecases := s.bridgeUseCases()
	return usecases.SendBridge(ctx, id, requestID, threadID, content, attachmentIDs...)
}

// SendBridgeCommand 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) SendBridgeCommand(ctx context.Context, cmd AIBridgeSendCommand) (*appresult.AIBridgeJob, error) {
	usecases := s.bridgeUseCases()
	return usecases.SendBridgeCommand(ctx, cmd)
}

func bridgeAPIConversationID(threadID string) string {
	hash := sha256.Sum256([]byte(threadID))
	return "bridge-api-" + hex.EncodeToString(hash[:16])
}

// publishBridgeAPIResult 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) publishBridgeAPIResult(ctx context.Context, id uint64, requestID string, conversation *do.AIConversation) error {
	usecases := s.bridgeUseCases()
	return usecases.publishBridgeAPIResult(ctx, id, requestID, conversation)
}

// reconcileBridgeAPIResults 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) reconcileBridgeAPIResults(ctx context.Context, a do.AIAccess, st *do.AIBridgeState) error {
	usecases := s.bridgeUseCases()
	return usecases.reconcileBridgeAPIResults(ctx, a, st)
}

// BridgeOfflineHistory 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) BridgeOfflineHistory(ctx context.Context, token string, threadID string) (*appresult.AIBridgeOfflineHistory, error) {
	usecases := s.bridgeUseCases()
	return usecases.BridgeOfflineHistory(ctx, token, threadID)
}

// ClaimBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ClaimBridge(ctx context.Context, token string, supportsAttachments ...bool) (*appresult.AIBridgeClaim, error) {
	usecases := s.bridgeUseCases()
	return usecases.ClaimBridge(ctx, token, supportsAttachments...)
}

// ClaimBridgeScheduled 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ClaimBridgeScheduled(ctx context.Context, token string, cmd AIBridgeClaimCommand) (*appresult.AIBridgeClaim, error) {
	usecases := s.bridgeUseCases()
	return usecases.ClaimBridgeScheduled(ctx, token, cmd)
}

// ReportBridge 保留原入口，具体编排交给独立用例协作者。
func (s *AIAppService) ReportBridge(ctx context.Context, token string, c AIBridgeReportCommand) error {
	usecases := s.bridgeUseCases()
	return usecases.ReportBridge(ctx, token, c)
}
