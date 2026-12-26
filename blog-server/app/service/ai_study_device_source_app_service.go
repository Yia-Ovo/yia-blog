package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"context"
	"errors"
	"time"
)

// deviceStudySource 设备写入和读取均核验真实仍归属的 Link，历史云端会话不代替设备来源授权。
func (s *AIAppService) deviceStudySource(ctx context.Context, access do.AIAccess, linkID string, topic ...string) (*do.AIStudyMemory, error) {
	if s.projectLinks == nil || s.projectLinkDomain == nil || s.studyDomain == nil || s.studyMemory == nil {
		return nil, common.ServerErr.WithMsg("项目训练记忆尚未配置。")
	}
	current, _, err := s.projectLinkDomain.AuthorizeOwner(ctx, access.AdminID)
	if err != nil {
		return nil, err
	}
	var projectID string
	err = s.projectLinks.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		source, err := s.projectLinkDomain.BuildProjectLinkContinuation(st, current, linkID, time.Now())
		if err != nil {
			return err
		}
		projectID = source.ProjectID
		return errStudyReadOnly
	})
	if err != nil && !errors.Is(err, errStudyReadOnly) {
		return nil, aiStorageError(err)
	}
	requested := ""
	if len(topic) != 0 {
		requested = topic[0]
	}
	studyID, err := s.studyDomain.ResolveStudyKey(access, projectID, requested)
	if err != nil {
		return nil, err
	}
	st, err := s.readStudy(ctx, access, studyID)
	if err != nil {
		return nil, err
	}
	st.OriginLinkID = linkID
	return st, nil
}
