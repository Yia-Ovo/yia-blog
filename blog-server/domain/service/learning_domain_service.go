package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var learningDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

type LearningDomainService struct{ access *AIDomainService }

func NewLearningDomainService(access *AIDomainService) *LearningDomainService {
	return &LearningDomainService{access: access}
}

// Authorize 复用现行资料所有者规则；不把所有超管都当成站主。
func (s *LearningDomainService) Authorize(ctx context.Context, id uint64) error {
	a, err := s.access.Access(ctx, id)
	if err != nil {
		return err
	}
	return s.access.PrivateWorkspace(a)
}

func (s *LearningDomainService) Filter(documents []do.LearningDocument, query string) ([]do.LearningDocument, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > consts.LearningMaxQueryRunes {
		return nil, common.ParamErr
	}
	result := []do.LearningDocument{}
	for _, d := range documents {
		if !learningPath(d.Path) {
			continue
		}
		text := strings.ToLower(d.Title + "\n" + d.Path + "\n" + d.Content)
		match := true
		for _, term := range strings.Fields(query) {
			if !strings.Contains(text, term) {
				match = false
				break
			}
		}
		if match {
			result = append(result, d)
		}
	}
	return result, nil
}

func learningPath(path string) bool {
	if strings.Contains(path, "\\") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." || part == "." || part == "" {
			return false
		}
	}
	for _, root := range consts.LearningRoots {
		if strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

func (s *LearningDomainService) Document(documents []do.LearningDocument, id string) (*do.LearningDocument, error) {
	if !learningDigest.MatchString(id) {
		return nil, common.ParamErr
	}
	for i := range documents {
		if documents[i].ID == id && learningPath(documents[i].Path) {
			return &documents[i], nil
		}
	}
	return nil, common.ParamErr.WithMsg("资料不存在或已更新，请刷新目录。")
}

func (s *LearningDomainService) AuthorizeState(state *do.LearningState, id uint64) error {
	if state.AdminID != id {
		return common.PermissionErr
	}
	return nil
}

// SavePosition 旧正文的滚动写入不能覆盖新版本进度；完成状态只能由用户显式提交。
func (s *LearningDomainService) SavePosition(state *do.LearningState, id uint64, document *do.LearningDocument, revision string, percent int, completed bool, now time.Time) error {
	if err := s.AuthorizeState(state, id); err != nil {
		return err
	}
	if revision != document.Revision || percent < 0 || percent > 100 {
		return common.ParamErr.WithMsg("正文已更新或进度无效，请重新打开资料。")
	}
	if state.Positions == nil {
		state.Positions = map[string]do.LearningPosition{}
	}
	if _, ok := state.Positions[document.ID]; !ok && len(state.Positions) >= consts.LearningMaxDocuments {
		return common.ParamErr
	}
	state.Positions[document.ID] = do.LearningPosition{DocumentID: document.ID, Revision: revision, Percent: percent, Completed: completed, UpdatedAt: now}
	return nil
}
