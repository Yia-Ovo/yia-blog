package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
)

// ArticleManagementDomainService 提供受身份与归属约束的私有文章读取用例。
// 复用内部读取和身份领域服务，不接触 HTTP、Redis 或持久化模型。
type ArticleManagementDomainService struct {
	articles *ArticleDomainService
	users    *UserDomainService
	admins   *AdminDomainService
}

// NewArticleManagementDomainService 显式装配私有读取需要的领域服务。
func NewArticleManagementDomainService(articles *ArticleDomainService, users *UserDomainService, admins *AdminDomainService) *ArticleManagementDomainService {
	return &ArticleManagementDomainService{articles: articles, users: users, admins: admins}
}

// ListMyArticles 仅查询当前用户作者的文章；客户端不能指定其他作者扩大范围。
func (s *ArticleManagementDomainService) ListMyArticles(ctx context.Context, userID uint64, query *do.ArticleQuery) ([]do.ArticleDO, int64, error) {
	if err := validateManagedArticleQuery(query); err != nil {
		return nil, 0, err
	}
	if err := s.ensureUser(ctx, userID); err != nil {
		return nil, 0, err
	}
	query.UserID = &userID
	query.AdminID = nil
	return s.articles.ListArticleByPage(ctx, query)
}

// GetMyArticle 对其他作者的文章返回不存在，不泄露其私有内容及存在性。
func (s *ArticleManagementDomainService) GetMyArticle(ctx context.Context, userID, articleID uint64) (*do.ArticleDO, error) {
	if err := s.ensureUser(ctx, userID); err != nil {
		return nil, err
	}
	article, err := s.articles.GetArticleById(ctx, articleID)
	if err != nil {
		return nil, err
	}
	if article.UserID != userID || article.AdminID != 0 {
		return nil, common.ArticleNotFoundErr
	}
	return article, nil
}

// ListAdminArticles 系统所有者与普通管理员均可管理全部文章。
func (s *ArticleManagementDomainService) ListAdminArticles(ctx context.Context, adminID uint64, query *do.ArticleQuery) ([]do.ArticleDO, int64, error) {
	if err := validateManagedArticleQuery(query); err != nil {
		return nil, 0, err
	}
	role, err := contentAdminRole(ctx, s.admins, adminID, "article.read")
	if err != nil {
		return nil, 0, err
	}
	query.UserID = nil
	query.AdminID = nil
	switch do.AdminArticleScope(role) {
	case "all":
	case "own":
		query.AdminID = &adminID
	default:
		return nil, 0, common.PermissionDeniedErr
	}
	return s.articles.ListArticleByPage(ctx, query)
}

// GetAdminArticle 管理详情仍须在领域入口验证当前管理员资格。
func (s *ArticleManagementDomainService) GetAdminArticle(ctx context.Context, adminID, articleID uint64) (*do.ArticleDO, error) {
	role, err := contentAdminRole(ctx, s.admins, adminID, "article.read")
	if err != nil {
		return nil, err
	}
	article, err := s.articles.GetArticleById(ctx, articleID)
	if err != nil {
		return nil, err
	}
	switch do.AdminArticleScope(role) {
	case "all":
	case "own":
		if article.AdminID != adminID || article.UserID != 0 {
			return nil, common.ArticleNotFoundErr
		}
	default:
		return nil, common.PermissionDeniedErr
	}
	return article, nil
}

// CreateAdminArticle 作者由可信操作者强制设置，不能创建其他账号名下的文章。
func (s *ArticleManagementDomainService) CreateAdminArticle(ctx context.Context, adminID uint64, article *do.ArticleCreate) error {
	if _, err := contentAdminRole(ctx, s.admins, adminID, "article.write"); err != nil {
		return err
	}
	if article == nil {
		return common.ParamErr
	}
	copy := *article
	copy.AdminID, copy.UserID = adminID, 0
	return s.articles.CreateArticle(ctx, &copy)
}

// UpdateAdminArticle 当前管理员角色管理全部文章，保留作者受限写入的防御路径。
func (s *ArticleManagementDomainService) UpdateAdminArticle(ctx context.Context, adminID uint64, article *do.ArticleDO) error {
	role, err := contentAdminRole(ctx, s.admins, adminID, "article.write")
	if err != nil {
		return err
	}
	if err := validateArticleUpdate(article); err != nil {
		return err
	}
	switch do.AdminArticleScope(role) {
	case "all":
		return s.articles.UpdateArticle(ctx, article)
	case "own":
	default:
		return common.PermissionDeniedErr
	}
	if err := s.ensureAdminArticleOwner(ctx, adminID, article.ID); err != nil {
		return err
	}
	writer, ok := s.articles.articleMysqlRepo.(repo.ArticleAdminScopedWriter)
	if !ok {
		return common.PermissionDeniedErr
	}
	return adminScopedArticleError(writer.UpdateAdminArticle(ctx, adminID, article))
}

// DeleteAdminArticle 当前管理员角色管理全部文章，受限路径仍由SQL约束双作者字段。
func (s *ArticleManagementDomainService) DeleteAdminArticle(ctx context.Context, adminID, articleID uint64) error {
	role, err := contentAdminRole(ctx, s.admins, adminID, "article.write")
	if err != nil {
		return err
	}
	if articleID == 0 {
		return common.ParamErr
	}
	switch do.AdminArticleScope(role) {
	case "all":
		return s.articles.DeleteArticle(ctx, articleID)
	case "own":
	default:
		return common.PermissionDeniedErr
	}
	if err := s.ensureAdminArticleOwner(ctx, adminID, articleID); err != nil {
		return err
	}
	writer, ok := s.articles.articleMysqlRepo.(repo.ArticleAdminScopedWriter)
	if !ok {
		return common.PermissionDeniedErr
	}
	return adminScopedArticleError(writer.DeleteAdminArticle(ctx, adminID, articleID))
}

func (s *ArticleManagementDomainService) ensureAdminArticleOwner(ctx context.Context, adminID, articleID uint64) error {
	article, err := s.articles.GetArticleById(ctx, articleID)
	if err != nil {
		return err
	}
	if article.AdminID != adminID || article.UserID != 0 {
		return common.PermissionDeniedErr
	}
	return nil
}

func adminScopedArticleError(err error) error {
	if errors.Is(err, repo.ErrNoRowsAffected) {
		return common.ArticleNotFoundErr
	}
	if err != nil {
		return common.DatabaseErr.WithErr(err)
	}
	return nil
}

func (s *ArticleManagementDomainService) ensureUser(ctx context.Context, userID uint64) error {
	if userID == 0 {
		return common.LoginNotLoginErr
	}
	user, err := s.users.FindUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil || user.ID != userID {
		return common.AuthErr
	}
	if user.Status != consts.UserStatusEnabled {
		return common.UserAccountDisabledErr
	}
	return nil
}

func validateManagedArticleQuery(query *do.ArticleQuery) error {
	if query == nil {
		return common.ParamErr
	}
	if query.Status != nil && (*query.Status < consts.ArticleStatusDraft || *query.Status > consts.ArticleStatusOffline) {
		return common.ParamErr
	}
	if query.IsTop != nil && *query.IsTop != consts.ArticleTopDisabled && *query.IsTop != consts.ArticleTopEnabled {
		return common.ParamErr
	}
	return nil
}
