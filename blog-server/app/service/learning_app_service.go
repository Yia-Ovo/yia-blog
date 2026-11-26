package service

import (
	"blog-server/api/dto"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domain "blog-server/domain/service"
	"context"
	"time"
)

type LearningAppService struct {
	domain    *domain.LearningDomainService
	documents repo.LearningDocumentRepo
	progress  repo.LearningProgressRepo
}

func NewLearningAppService(d *domain.LearningDomainService, documents repo.LearningDocumentRepo, progress repo.LearningProgressRepo) *LearningAppService {
	return &LearningAppService{domain: d, documents: documents, progress: progress}
}

func (s *LearningAppService) List(ctx context.Context, id uint64, query string) (*dto.LearningList, error) {
	if err := s.domain.Authorize(ctx, id); err != nil {
		return nil, err
	}
	documents, err := s.documents.Documents(ctx)
	if err != nil {
		return nil, aiStorageError(err)
	}
	documents, err = s.domain.Filter(documents, query)
	if err != nil {
		return nil, err
	}
	v := &dto.LearningList{Documents: []dto.LearningDocument{}}
	err = s.progress.Update(ctx, id, func(state *do.LearningState) error {
		if err := s.domain.AuthorizeState(state, id); err != nil {
			return err
		}
		for _, d := range documents {
			p := state.Positions[d.ID]
			v.Documents = append(v.Documents, convert.LearningToDTO(d, &p, false))
		}
		return nil
	})
	return v, aiStorageError(err)
}

func (s *LearningAppService) Document(ctx context.Context, id uint64, documentID string) (*dto.LearningDocument, error) {
	if err := s.domain.Authorize(ctx, id); err != nil {
		return nil, err
	}
	documents, err := s.documents.Documents(ctx)
	if err != nil {
		return nil, aiStorageError(err)
	}
	d, err := s.domain.Document(documents, documentID)
	if err != nil {
		return nil, err
	}
	var v dto.LearningDocument
	err = s.progress.Update(ctx, id, func(state *do.LearningState) error {
		if err := s.domain.AuthorizeState(state, id); err != nil {
			return err
		}
		p := state.Positions[d.ID]
		v = convert.LearningToDTO(*d, &p, true)
		return nil
	})
	return &v, aiStorageError(err)
}

// LearningProgressCommand 由HTTP正文与鉴权身份组合，客户端不能指定归属账号。
type LearningProgressCommand struct {
	AdminID      uint64
	ID, Revision string
	Percent      int
	Completed    bool
}

func (s *LearningAppService) SaveProgress(ctx context.Context, c LearningProgressCommand) error {
	if err := s.domain.Authorize(ctx, c.AdminID); err != nil {
		return err
	}
	documents, err := s.documents.Documents(ctx)
	if err != nil {
		return aiStorageError(err)
	}
	d, err := s.domain.Document(documents, c.ID)
	if err != nil {
		return err
	}
	return aiStorageError(s.progress.Update(ctx, c.AdminID, func(state *do.LearningState) error {
		return s.domain.SavePosition(state, c.AdminID, d, c.Revision, c.Percent, c.Completed, time.Now())
	}))
}
