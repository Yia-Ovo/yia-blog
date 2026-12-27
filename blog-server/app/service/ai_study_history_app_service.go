package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
)

// AIStudyHistoryCommand 保留查询原文的定位条件，身份由现行账号或配对凭据计算。
type AIStudyHistoryCommand struct {
	OriginLinkID string
	StudyID      string
	Query        do.AIStudyHistoryQuery
}

// StudyHistory 返回管理员已归属项目的完整历史原文页。
func (s *AIAppService) StudyHistory(ctx context.Context, adminID uint64, cmd AIStudyHistoryCommand) (*do.AIStudyHistoryPage, error) {
	access, err := s.access(ctx, adminID)
	if err != nil {
		return nil, err
	}
	st, err := s.studySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	return s.readStudyHistory(ctx, access, st, cmd.Query)
}

// DeviceStudyHistory 复核真实设备和 Link，不以可见的主题名称代替来源权限。
func (s *AIAppService) DeviceStudyHistory(ctx context.Context, token string, cmd AIStudyHistoryCommand) (*do.AIStudyHistoryPage, error) {
	access, err := s.studyDeviceAccess(ctx, token)
	if err != nil {
		return nil, err
	}
	st, err := s.deviceStudySource(ctx, access, cmd.OriginLinkID, cmd.StudyID)
	if err != nil {
		return nil, err
	}
	return s.readStudyHistory(ctx, access, st, cmd.Query)
}

func (s *AIAppService) readStudyHistory(ctx context.Context, access do.AIAccess, st *do.AIStudyMemory, query do.AIStudyHistoryQuery) (*do.AIStudyHistoryPage, error) {
	history, ok := s.studyMemory.(repo.AIStudyHistoryRepo)
	if !ok || s.studyDomain == nil {
		return nil, common.Errno{Code: 503, Msg: "当前记忆仓储暂不支持历史原文读取。"}
	}
	selection, err := s.studyDomain.HistorySelection(st, access, query)
	if err != nil {
		return nil, err
	}
	source, err := history.WalkStudyHistory(ctx, access.AdminID, st.StudyID, func(record do.AIStudyHistoryRecord) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if record.Turn != nil {
			return selection.AddTurn(*record.Turn, record.Source)
		}
		return selection.ReadArchive(record.Archive, record.Source)
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return selection.Finish(source)
}
