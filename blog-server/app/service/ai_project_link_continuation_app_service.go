package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"time"
)

var errProjectContinuationReadOnly = errors.New("AI project continuation read-only completed")

// ConfigureProjectLinks 仅在IOC初始化时连接现有私有项目仓储。
func (s *AIAppService) ConfigureProjectLinks(storage repo.AIProjectLinkRepo, domain *domainservice.AIProjectLinkDomainService) {
	s.projectLinks, s.projectLinkDomain = storage, domain
}

func (s *AIAppService) projectLinkContinuation(ctx context.Context, access do.AIAccess, conversationID, linkID string) (*do.AIProjectLinkContinuation, error) {
	if err := s.domain.PrivateWorkspace(access); err != nil {
		return nil, err
	}
	var saved *do.AIProjectLinkContinuation
	err := s.update(ctx, access, func(state *do.AIState) error {
		var e error
		saved, e = s.domain.SavedProjectLinkContinuation(state, access, conversationID, linkID)
		if e != nil {
			return e
		}
		return errProjectContinuationReadOnly
	})
	if err != nil && !errors.Is(err, errProjectContinuationReadOnly) {
		return nil, aiStorageError(err)
	}
	if saved != nil {
		return saved, nil
	}
	if s.projectLinks == nil || s.projectLinkDomain == nil {
		return nil, common.ServerErr.WithMsg("项目互通接续尚未配置。")
	}
	current, _, err := s.projectLinkDomain.AuthorizeOwner(ctx, access.AdminID)
	if err != nil {
		return nil, err
	}
	var result *do.AIProjectLinkContinuation
	err = s.projectLinks.Update(ctx, access.AdminID, func(state *do.ProjectLinkState) error {
		var e error
		result, e = s.projectLinkDomain.BuildProjectLinkContinuation(state, current, linkID, time.Now())
		if e != nil {
			return e
		}
		return errProjectContinuationReadOnly
	})
	if err != nil && !errors.Is(err, errProjectContinuationReadOnly) {
		return nil, aiStorageError(err)
	}
	return result, nil
}
