/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-05-29 17:00:00
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-07-09 09:05:36
 * @FilePath: \yia-blog\blog-server\app\service\article_app_service.go
 * @Description: 文章应用服务 - 业务编排、缓存处理、流程调度
 * Copyright (c) 2026 by Yia 1372594487@qq.com, All Rights Reserved.
 */
package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/logger"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/domain/service"
	"context"
	"strconv"

	"go.uber.org/zap"
)

// ArticleAppService 应用服务：仅做流程编排 + 缓存处理
type ArticleAppService struct {
	articleDomainService *service.ArticleDomainService           // 领域服务（纯业务）
	cache                *readCacheState                         // 公开正文缓存，不包含作者资料
	userDomainService    *service.UserDomainService              // 关联文章作者（普通用户）信息
	adminDomainService   *service.AdminDomainService             // 关联文章作者（管理员）信息
	articleManagement    *service.ArticleManagementDomainService // 管理员内容授权与作者范围
}

// NewArticleAppService 构造函数：依赖外部注入，无强耦合
func NewArticleAppService(
	domainService *service.ArticleDomainService,
	redisRepo repo.ReadCacheRepo,
	userDomainService *service.UserDomainService,
	adminDomainService *service.AdminDomainService,
) *ArticleAppService {
	return &ArticleAppService{
		articleDomainService: domainService,
		cache:                newReadCacheState(redisRepo),
		userDomainService:    userDomainService,
		adminDomainService:   adminDomainService,
		articleManagement:    service.NewArticleManagementDomainService(domainService, userDomainService, adminDomainService),
	}
}

// CreateArticle 创建文章：调用领域服务
func (s *ArticleAppService) CreateArticle(ctx context.Context, userID uint64, req *dto.CreateArticleReq) error {
	if req == nil {
		logger.Warn("创建文章参数为空")
		return common.ParamErr
	}

	// DTO 转换为领域对象
	articleDO := &do.ArticleCreate{
		UserID:        userID,
		AdminID:       0,
		Title:         req.Title,
		Cover:         req.Cover,
		Summary:       req.Summary,
		Content:       req.Content,
		CategoryID:    req.CategoryID,
		TagIDs:        req.TagIDs,
		Status:        req.Status,
		Sort:          req.Sort,
		IsTop:         req.IsTop,
		CommentStatus: req.CommentStatus,
		PublishAt:     req.PublishAt,
	}

	// 1. 执行核心业务逻辑
	err := s.articleDomainService.CreateArticle(ctx, articleDO)
	if err != nil {
		logger.Error("创建文章失败", zap.String("title", req.Title), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("创建文章成功", zap.String("title", req.Title))
	return nil
}

// AdminCreateArticle 创建文章（管理员）：作者 = 当前管理员（admin_id=adminID, user_id=0）
func (s *ArticleAppService) AdminCreateArticle(ctx context.Context, adminID uint64, req *dto.CreateArticleReq) error {
	if req == nil {
		logger.Warn("创建文章参数为空")
		return common.ParamErr
	}

	// DTO 转换为领域对象：作者为管理员
	articleDO := &do.ArticleCreate{
		UserID:        0,
		AdminID:       adminID,
		Title:         req.Title,
		Cover:         req.Cover,
		Summary:       req.Summary,
		Content:       req.Content,
		CategoryID:    req.CategoryID,
		TagIDs:        req.TagIDs,
		Status:        req.Status,
		Sort:          req.Sort,
		IsTop:         req.IsTop,
		CommentStatus: req.CommentStatus,
		PublishAt:     req.PublishAt,
	}

	err := s.articleManagement.CreateAdminArticle(ctx, adminID, articleDO)
	if err != nil {
		logger.Error("管理员创建文章失败", zap.String("title", req.Title), zap.Uint64("admin_id", adminID), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("管理员创建文章成功", zap.String("title", req.Title), zap.Uint64("admin_id", adminID))
	return nil
}

// ListArticleByPage 分页查询文章
func (s *ArticleAppService) ListArticleByPage(ctx context.Context, req *dto.ArticlePageQuery) (*dto.PageResult, error) {
	if req == nil {
		logger.Warn("文章分页查询参数为空")
		return nil, common.ParamErr
	}

	query := &do.ArticleQuery{
		ExcludeIDs: req.ExcludeIDs,
		PageNum:    req.PageNum,
		PageSize:   req.PageSize,
		Title:      req.Title,
		CategoryID: req.CategoryID,
		Status:     req.Status,
		IsTop:      req.IsTop,
	}

	page, err := s.readPublicArticlePage(ctx, query)
	if err != nil {
		logger.Error("分页查询文章失败", zap.Error(err))
		return nil, err
	}
	articleDOList, total := page.Items, page.Total

	// 组装返回
	authors := s.resolvePageAuthors(ctx, articleDOList)
	respList := make([]map[string]interface{}, 0, len(articleDOList))
	for _, articleDO := range articleDOList {
		respList = append(respList, map[string]interface{}{
			"id":          articleDO.ID,
			"title":       articleDO.Title,
			"cover":       articleDO.Cover,
			"summary":     articleDO.Summary,
			"category_id": articleDO.CategoryID,
			"sort":        articleDO.Sort,
			"status":      articleDO.Status,
			"is_top":      articleDO.IsTop,
			"views":       articleDO.Views,
			"likes":       articleDO.Likes,
			"comments":    articleDO.Comments,
			"publish_at":  articleDO.PublishAt,
			"created_at":  articleDO.CreateAt,
			"updated_at":  articleDO.UpdateAt,
			"author":      authors[authorRef{userID: articleDO.UserID, adminID: articleDO.AdminID}],
		})
	}

	// 查询与响应共用 Domain 归一化后的分页值，原始请求可能为 0 或超出上限。
	pages := (total + int64(query.PageSize) - 1) / int64(query.PageSize)
	return &dto.PageResult{
		Total:    total,
		Pages:    int(pages),
		List:     respList,
		PageNum:  query.PageNum,
		PageSize: query.PageSize,
	}, nil
}

// GetArticleById 根据ID查询文章详情
func (s *ArticleAppService) GetArticleById(ctx context.Context, id uint64) (map[string]interface{}, error) {
	if id <= 0 {
		logger.Warn("文章ID非法")
		return nil, common.ParamErr
	}

	articleDO, err := readThrough(ctx, s.cache, "detail:"+strconv.FormatUint(id, 10), common.ArticleNotFoundErr, func(ctx context.Context) (*do.ArticleDO, error) {
		return s.articleDomainService.GetPublicArticleByID(ctx, id)
	}, func(value *do.ArticleDO) bool { return value != nil && value.ID == id })
	if err != nil {
		logger.Error("查询文章详情失败", zap.Uint64("id", id), zap.Error(err))
		return nil, err
	}
	// 缓存可能在其他实例失效失败后仍存在，公开资格始终由当前数据库状态决定。
	if err := s.articleDomainService.EnsurePublicArticle(ctx, id); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"id":             articleDO.ID,
		"user_id":        articleDO.UserID,
		"admin_id":       articleDO.AdminID,
		"title":          articleDO.Title,
		"cover":          articleDO.Cover,
		"summary":        articleDO.Summary,
		"content":        articleDO.Content,
		"category_id":    articleDO.CategoryID,
		"tag_ids":        articleDO.TagIDs,
		"status":         articleDO.Status,
		"sort":           articleDO.Sort,
		"views":          articleDO.Views,
		"likes":          articleDO.Likes,
		"comments":       articleDO.Comments,
		"is_top":         articleDO.IsTop,
		"comment_status": articleDO.CommentStatus,
		"publish_at":     articleDO.PublishAt,
		"create_at":      articleDO.CreateAt,
		"update_at":      articleDO.UpdateAt,
		"author":         s.resolveAuthor(ctx, articleDO.UserID, articleDO.AdminID),
	}, nil
}

// UpdateArticle 更新文章（普通用户）：仅能更新本人文章
func (s *ArticleAppService) UpdateArticle(ctx context.Context, userID uint64, req *dto.UpdateArticleReq) error {
	if req.ID <= 0 {
		logger.Warn("文章ID非法")
		return common.ParamErr
	}

	articleDO := buildArticleUpdateDO(req)

	err := s.articleDomainService.UpdateArticleByUser(ctx, userID, articleDO)
	if err != nil {
		logger.Error("更新文章失败", zap.Uint64("id", req.ID), zap.Uint64("user_id", userID), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("更新文章成功", zap.Uint64("id", req.ID), zap.Uint64("user_id", userID))
	return nil
}

// AdminUpdateArticle 编排管理员文章更新，范围由领域层按当前角色核验。
func (s *ArticleAppService) AdminUpdateArticle(ctx context.Context, adminID uint64, req *dto.UpdateArticleReq) error {
	if req == nil || req.ID <= 0 {
		logger.Warn("文章ID非法")
		return common.ParamErr
	}

	articleDO := buildArticleUpdateDO(req)

	err := s.articleManagement.UpdateAdminArticle(ctx, adminID, articleDO)
	if err != nil {
		logger.Error("管理员更新文章失败", zap.Uint64("id", req.ID), zap.Uint64("admin_id", adminID), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("管理员更新文章成功", zap.Uint64("id", req.ID), zap.Uint64("admin_id", adminID))
	return nil
}

// DeleteArticle 删除文章（普通用户）：仅能删除本人文章
func (s *ArticleAppService) DeleteArticle(ctx context.Context, userID uint64, id uint64) error {
	if id <= 0 {
		logger.Warn("文章ID非法")
		return common.ParamErr
	}

	err := s.articleDomainService.DeleteArticleByUser(ctx, userID, id)
	if err != nil {
		logger.Error("删除文章失败", zap.Uint64("id", id), zap.Uint64("user_id", userID), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("删除文章成功", zap.Uint64("id", id), zap.Uint64("user_id", userID))
	return nil
}

// AdminDeleteArticle 删除文章，具体作者范围由领域授权决定。
func (s *ArticleAppService) AdminDeleteArticle(ctx context.Context, adminID uint64, id uint64) error {
	if id <= 0 {
		logger.Warn("文章ID非法")
		return common.ParamErr
	}

	err := s.articleManagement.DeleteAdminArticle(ctx, adminID, id)
	if err != nil {
		logger.Error("管理员删除文章失败", zap.Uint64("id", id), zap.Uint64("admin_id", adminID), zap.Error(err))
		return err
	}

	s.cache.invalidate()
	logger.Info("管理员删除文章成功", zap.Uint64("id", id), zap.Uint64("admin_id", adminID))
	return nil
}

// buildArticleUpdateDO 从更新请求构建领域对象（不含作者字段，作者由归属校验/既有行决定）
func buildArticleUpdateDO(req *dto.UpdateArticleReq) *do.ArticleDO {
	return &do.ArticleDO{
		ID:            req.ID,
		Title:         req.Title,
		Cover:         req.Cover,
		Summary:       req.Summary,
		Content:       req.Content,
		CategoryID:    req.CategoryID,
		TagIDs:        req.TagIDs,
		Status:        req.Status,
		Sort:          req.Sort,
		IsTop:         req.IsTop,
		CommentStatus: req.CommentStatus,
		PublishAt:     req.PublishAt,
	}
}

// authorRef 作者引用（user_id/admin_id 二选一），用作同页作者去重的 map key
type authorRef struct {
	userID  uint64
	adminID uint64
}

// resolveAuthor 按作者引用（user_id/admin_id 二选一，非零者为作者）实时关联作者信息。
// 作者不存在或查询失败时返回 nil（响应中为 null），不影响文章本身的读取。
func (s *ArticleAppService) resolveAuthor(ctx context.Context, userID, adminID uint64) *dto.AuthorInfo {
	switch {
	case userID != 0:
		userDO, err := s.userDomainService.FindUserByID(ctx, userID)
		if err != nil || userDO == nil {
			logger.Warn("加载文章作者信息失败（用户）", zap.Uint64("user_id", userID), zap.Error(err))
			return nil
		}
		return &dto.AuthorInfo{
			Type:      consts.AuthorTypeUser,
			Name:      userDO.NickName,
			Avatar:    userDO.Avatar,
			Signature: userDO.Signature,
		}
	case adminID != 0:
		adminDO, err := s.adminDomainService.FindAdminByID(ctx, adminID)
		if err != nil || adminDO == nil {
			logger.Warn("加载文章作者信息失败（管理员）", zap.Uint64("admin_id", adminID), zap.Error(err))
			return nil
		}
		// Remark 是后台内部备注，不能作为公开作者签名输出。
		return &dto.AuthorInfo{
			Type:   consts.AuthorTypeAdmin,
			Name:   adminDO.AdminName,
			Avatar: adminDO.Avatar,
		}
	default:
		return nil
	}
}

// resolvePageAuthors 每类作者只批量读取一次；资料不进入分页缓存，缺失或查询失败保持 null。
func (s *ArticleAppService) resolvePageAuthors(ctx context.Context, articles []articleListItem) map[authorRef]*dto.AuthorInfo {
	users, admins := make(map[uint64]struct{}), make(map[uint64]struct{})
	userIDs, adminIDs := make([]uint64, 0), make([]uint64, 0)
	for _, article := range articles {
		// 保持既有用户作者优先规则，双引用的历史行不会回退为管理员作者。
		if article.UserID != 0 {
			if _, exists := users[article.UserID]; !exists {
				users[article.UserID] = struct{}{}
				userIDs = append(userIDs, article.UserID)
			}
		} else if article.AdminID != 0 {
			if _, exists := admins[article.AdminID]; !exists {
				admins[article.AdminID] = struct{}{}
				adminIDs = append(adminIDs, article.AdminID)
			}
		}
	}
	var userProfiles map[uint64]*do.UserDO
	var adminProfiles map[uint64]*do.AdminDO
	if len(userIDs) > 0 {
		profiles, err := s.userDomainService.FindUsersByIDs(ctx, userIDs)
		if err != nil {
			logger.Warn("[APP] 批量加载文章用户作者失败", zap.Error(err))
		} else {
			userProfiles = profiles
		}
	}
	if len(adminIDs) > 0 {
		profiles, err := s.adminDomainService.FindAdminsByIDs(ctx, adminIDs)
		if err != nil {
			logger.Warn("[APP] 批量加载文章管理员作者失败", zap.Error(err))
		} else {
			adminProfiles = profiles
		}
	}
	authors := make(map[authorRef]*dto.AuthorInfo, len(articles))
	for _, article := range articles {
		ref := authorRef{userID: article.UserID, adminID: article.AdminID}
		if _, exists := authors[ref]; exists {
			continue
		}
		var author *dto.AuthorInfo
		if article.UserID != 0 {
			if user := userProfiles[article.UserID]; user != nil {
				author = &dto.AuthorInfo{Type: consts.AuthorTypeUser, Name: user.NickName, Avatar: user.Avatar, Signature: user.Signature}
			}
		} else if admin := adminProfiles[article.AdminID]; admin != nil {
			// Remark 是内部备注，仅投影现有公开作者字段。
			author = &dto.AuthorInfo{Type: consts.AuthorTypeAdmin, Name: admin.AdminName, Avatar: admin.Avatar}
		}
		authors[ref] = author
	}
	return authors
}
