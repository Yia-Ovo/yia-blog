package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var aiImportedIDPattern = regexp.MustCompile(`^[a-z0-9-]{16,64}$`)

// ValidateImportCatalog 限定现行资料所有者和受控会话标识，归档不删除历史。
func (s *AIDomainService) ValidateImportCatalog(access do.AIAccess, entries []do.AIImportCatalogEntry, observedAt time.Time) error {
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if observedAt.IsZero() || len(entries) == 0 || len(entries) > 100 {
		return common.ParamErr
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !aiImportedIDPattern.MatchString(entry.ID) || seen[entry.ID] {
			return common.ParamErr
		}
		seen[entry.ID] = true
	}
	return nil
}

func (s *AIDomainService) ArchiveImportedThread(value *do.AIImportedThread, access do.AIAccess, archived bool, observedAt time.Time) error {
	if err := s.ValidateImportedThread(value, access, false); err != nil {
		return err
	}
	if observedAt.IsZero() {
		return common.ParamErr
	}
	value.Archived, value.CatalogUpdatedAt = &archived, observedAt
	return nil
}

// ActiveImportedThread 未知目录状态不能被推断为活跃；只影响网页访问，不删除同步副本。
func (s *AIDomainService) ActiveImportedThread(value *do.AIImportedThread, access do.AIAccess, withMessages bool) error {
	if err := s.ValidateImportedThread(value, access, withMessages); err != nil {
		return err
	}
	if value.Archived == nil || *value.Archived {
		return common.PermissionErr.WithMsg("这段本地会话已归档或目录状态尚未同步。")
	}
	return nil
}

// ActiveImportedThreads 隔离单条格式异常；身份或所有者错误仍拒绝整个列表。
func (s *AIDomainService) ActiveImportedThreads(values []do.AIImportedThread, access do.AIAccess) ([]do.AIImportedThread, error) {
	if err := s.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	result := []do.AIImportedThread{}
	for _, value := range values {
		if value.AdminID != access.AdminID {
			return nil, common.PermissionErr
		}
		if err := s.ValidateImportedThread(&value, access, false); err != nil {
			continue
		}
		if value.Archived != nil && !*value.Archived {
			result = append(result, value)
		}
	}
	return result, nil
}

// ImportedConversationVisible 关联网页副本与原聊天遵守同一个目录状态。
func (s *AIDomainService) ImportedConversationVisible(value do.AIConversation, activeIDs map[string]bool) bool {
	return value.OriginImportID == "" || activeIDs[value.OriginImportID]
}

func (s *AIDomainService) ImportedConversationAccess(value do.AIConversation, access do.AIAccess, activeIDs map[string]bool) error {
	if value.OriginImportID == "" {
		return nil
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if !s.ImportedConversationVisible(value, activeIDs) {
		return common.PermissionErr.WithMsg("原本地会话已归档或目录状态尚未同步。")
	}
	return nil
}

// RefreshBridgeImportedThread 以已落盘的当前目录状态更新可继续的会话集合。
func (s *AIDomainService) RefreshBridgeImportedThread(state *do.AIBridgeState, access do.AIAccess, value *do.AIImportedThread) error {
	if err := s.AuthorizeBridge(state, access); err != nil {
		return err
	}
	if err := s.ValidateImportedThread(value, access, false); err != nil {
		return err
	}
	if value.Archived != nil && !*value.Archived {
		state.Threads[value.ID] = value.Workspace
	} else {
		delete(state.Threads, value.ID)
	}
	return nil
}

func (s *AIDomainService) ActiveBridgeThreadIDs(state *do.AIBridgeState, access do.AIAccess, activeIDs map[string]bool) ([]string, error) {
	if err := s.AuthorizeBridge(state, access); err != nil {
		return nil, err
	}
	result := []string{}
	for id := range state.Threads {
		if activeIDs[id] {
			result = append(result, id)
		}
	}
	return result, nil
}

// ImportedContextMode 禁止通过通用聊天入口注入本地项目历史。
func (s *AIDomainService) ImportedContextMode(access do.AIAccess, mode string) error {
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if mode != consts.AIContextProject {
		return common.ParamErr.WithMsg("继续本地历史时请开启项目资料模式。")
	}
	return nil
}

// ValidateImportedThread 将超管、资料所有者、项目范围和消息白名单作为所有入口的领域规则。
func (s *AIDomainService) ValidateImportedThread(value *do.AIImportedThread, access do.AIAccess, withMessages bool) error {
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	if value == nil || value.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if !aiImportedIDPattern.MatchString(value.ID) || strings.TrimSpace(value.Title) == "" || !utf8.ValidString(value.Title) || utf8.RuneCountInString(value.Title) > 200 || value.UpdatedAt.IsZero() {
		return common.ParamErr
	}
	if value.Workspace != "yia-blog" && value.Workspace != "yia-project" {
		return common.ParamErr.WithMsg("仅允许同步 yia-blog / yia-project 的会话。")
	}
	if (value.Archived == nil) != value.CatalogUpdatedAt.IsZero() {
		return common.ParamErr.WithMsg("归档状态与目录更新时间须同时提供。")
	}
	if !withMessages {
		return nil
	}
	if len(value.Messages) == 0 || len(value.Messages) > consts.AIImportMaxMessages {
		return common.ParamErr
	}
	ids := make(map[string]bool, len(value.Messages))
	requestIDs := make(map[string]bool)
	for _, message := range value.Messages {
		if message.Role != consts.AIRoleUser && message.Role != consts.AIRoleAssistant {
			return common.ParamErr
		}
		if message.ID == "" || len(message.ID) > 128 || ids[message.ID] || !utf8.ValidString(message.ID) || strings.TrimSpace(message.Content) == "" || !utf8.ValidString(message.Content) || len(message.Content) > 100000 {
			return common.ParamErr
		}
		ids[message.ID] = true
		if message.RequestID != "" {
			if message.Role != consts.AIRoleUser || !aiIDPattern.MatchString(message.RequestID) || requestIDs[message.RequestID] {
				return common.ParamErr
			}
			requestIDs[message.RequestID] = true
		}
	}
	return nil
}
