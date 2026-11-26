package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
	"blog-server/infra/model"
)

func LearningToDTO(d do.LearningDocument, p *do.LearningPosition, includeContent bool) dto.LearningDocument {
	v := dto.LearningDocument{ID: d.ID, Path: d.Path, Title: d.Title, Category: d.Category, Format: d.Format, Revision: d.Revision, UpdatedAt: d.UpdatedAt}
	if includeContent {
		v.Content = d.Content
	}
	if p != nil && p.Revision == d.Revision {
		v.Progress = &dto.LearningPosition{DocumentID: p.DocumentID, Revision: p.Revision, Percent: p.Percent, Completed: p.Completed, UpdatedAt: p.UpdatedAt}
	}
	return v
}

func LearningFromModel(v model.LearningStateModel) do.LearningState {
	s := do.LearningState{AdminID: v.AdminID, Positions: map[string]do.LearningPosition{}}
	for id, p := range v.Positions {
		s.Positions[id] = do.LearningPosition{DocumentID: p.DocumentID, Revision: p.Revision, Percent: p.Percent, Completed: p.Completed, UpdatedAt: p.UpdatedAt}
	}
	return s
}

func LearningToModel(s *do.LearningState) model.LearningStateModel {
	v := model.LearningStateModel{Version: 1, AdminID: s.AdminID, Positions: map[string]model.LearningPositionModel{}}
	for id, p := range s.Positions {
		v.Positions[id] = model.LearningPositionModel{DocumentID: p.DocumentID, Revision: p.Revision, Percent: p.Percent, Completed: p.Completed, UpdatedAt: p.UpdatedAt}
	}
	return v
}
