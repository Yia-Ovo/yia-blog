package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
)

// SavedStudyProjectID 仅返回服务器曾核验并固定的项目身份，旧无身份快照不猜项目。
func (s *AIDomainService) SavedStudyProjectID(state *do.AIState, access do.AIAccess, linkID string) (string, error) {
	allowed, err := s.SavedStudySource(state, access, linkID)
	if err != nil {
		return "", err
	}
	if allowed {
		for _, c := range state.Conversations {
			if c.OriginLinkID == linkID && c.OriginLinkProjectID != "" && c.ContextMode == consts.AIContextProject && c.OriginImportID == "" && c.ForkSnapshotID == "" && c.SharedRecordID == "" {
				return c.OriginLinkProjectID, nil
			}
		}
		// 旧快照没有可信项目字段时让 App 继续核验真实 Link，不从背景正文猜项目。
		return "", nil
	}
	return "", common.ParamErr.WithMsg("训练来源已清理且没有可信项目身份，请重新关联。")
}

// BindStudyConversation 固定一段项目聊天的稳定训练身份，切模型不创建另一份记忆。
func (s *AIDomainService) BindStudyConversation(state *do.AIState, access do.AIAccess, id, studyID string, verifiedProjectID ...string) error {
	if state == nil || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if err := s.PrivateWorkspace(access); err != nil {
		return err
	}
	c, err := s.Conversation(state, access.AdminID, id)
	if err != nil {
		return err
	}
	projectID, _, found := strings.Cut(studyID, ":")
	if !found {
		return common.ParamErr
	}
	resolved, err := NewAIStudyMemoryDomainService().ResolveStudyKey(access, projectID, studyID)
	if err != nil {
		return err
	}
	if resolved != studyID || len(verifiedProjectID) > 1 || (len(verifiedProjectID) == 1 && verifiedProjectID[0] != projectID) {
		return common.ParamErr.WithMsg("训练身份与已核验项目来源不一致。")
	}
	if c.OriginLinkProjectID != "" && c.OriginLinkProjectID != projectID {
		return common.ParamErr.WithMsg("训练身份与已核验项目来源不一致。")
	}
	if c.OriginLinkProjectID == "" && len(verifiedProjectID) != 1 {
		return common.ParamErr.WithMsg("旧训练来源需要重新核验真实项目关联。")
	}
	if valid, err := s.SavedStudySource(state, access, c.OriginLinkID); err != nil || !valid {
		if err != nil {
			return err
		}
		return common.ParamErr.WithMsg("训练聊天来源无效。")
	}
	if c.StudyID != "" && c.StudyID != studyID {
		return studyConflict("聊天已绑定另一训练主题，请新建聊天。")
	}
	if c.OriginLinkProjectID == "" {
		// 此参数只由 App 传入刚经领域服务核验的项目身份，不能直接取自 HTTP DTO。
		c.OriginLinkProjectID = verifiedProjectID[0]
	}
	c.StudyID = studyID
	return nil
}
