package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"fmt"
	"testing"
)

type unifiedAdminArticleRepo struct {
	repo.ArticleMysqlRepo
	article *model.ArticleModel
	query   *do.ArticleQuery
	created *model.ArticleModel
	updated *model.ArticleModel
	reads   int
	deletes int
}

func (r *unifiedAdminArticleRepo) GetArticleById(context.Context, uint64) (*model.ArticleModel, error) {
	r.reads++
	return r.article, nil
}
func (r *unifiedAdminArticleRepo) ListArticleByPage(_ context.Context, query *do.ArticleQuery) ([]*model.ArticleModel, int64, error) {
	r.reads++
	copy := *query
	r.query = &copy
	return []*model.ArticleModel{r.article}, 1, nil
}
func (r *unifiedAdminArticleRepo) CreateArticle(_ context.Context, article *model.ArticleModel) error {
	r.created = article
	return nil
}
func (r *unifiedAdminArticleRepo) UpdateArticle(_ context.Context, article *model.ArticleModel) error {
	r.updated = article
	return nil
}
func (r *unifiedAdminArticleRepo) DeleteArticle(context.Context, uint64) error {
	r.deletes++
	return nil
}

func TestUnifiedAdministratorManagesAllArticleAuthors(t *testing.T) {
	for _, role := range []int{do.AdminRoleOwner, do.AdminRoleNormal} {
		for _, author := range []struct{ user, admin uint64 }{{7, 0}, {0, 8}} {
			t.Run(fmt.Sprintf("role-%d-user-%d-admin-%d", role, author.user, author.admin), func(t *testing.T) {
				ctx := context.Background()
				r := &unifiedAdminArticleRepo{article: &model.ArticleModel{ID: 3, UserID: author.user, AdminID: author.admin, Content: "private draft"}}
				admins := contentTestAdminDomain(&contentTestAdmins{admin: &model.AdminModel{ID: 9, Role: role, Status: 1}})
				s := NewArticleManagementDomainService(NewArticleDomainService(r), nil, admins)
				query := &do.ArticleQuery{UserID: &author.user, AdminID: &author.admin}
				if _, _, err := s.ListAdminArticles(ctx, 9, query); err != nil || r.query.UserID != nil || r.query.AdminID != nil {
					t.Fatalf("all scope lost: query=%+v err=%v", r.query, err)
				}
				if article, err := s.GetAdminArticle(ctx, 9, 3); err != nil || article.Content != "private draft" {
					t.Fatalf("foreign author draft inaccessible: %+v %v", article, err)
				}
				if err := s.UpdateAdminArticle(ctx, 9, &do.ArticleDO{ID: 3, Title: "Updated", Content: "Updated body", UserID: 99, AdminID: 99}); err != nil || r.updated == nil || r.updated.UserID != author.user || r.updated.AdminID != author.admin {
					t.Fatalf("update changed authors or failed: %+v %v", r.updated, err)
				}
				if err := s.DeleteAdminArticle(ctx, 9, 3); err != nil || r.deletes != 1 {
					t.Fatalf("delete failed: deletes=%d err=%v", r.deletes, err)
				}
				if err := s.CreateAdminArticle(ctx, 9, &do.ArticleCreate{Title: "New", Content: "New body", UserID: 99, AdminID: 99}); err != nil || r.created == nil || r.created.UserID != 0 || r.created.AdminID != 9 {
					t.Fatalf("create trusted author lost: %+v %v", r.created, err)
				}
			})
		}
	}
}

func TestLegacyRolesCannotWriteArticlesBeforeMigration(t *testing.T) {
	for _, role := range []int{do.AdminRoleEditor, do.AdminRoleModerator, 9} {
		r := &unifiedAdminArticleRepo{}
		admins := contentTestAdminDomain(&contentTestAdmins{admin: &model.AdminModel{ID: 9, Role: role, Status: 1}})
		s := NewArticleManagementDomainService(NewArticleDomainService(r), nil, admins)
		for _, err := range []error{
			s.CreateAdminArticle(context.Background(), 9, &do.ArticleCreate{Title: "New", Content: "Body"}),
			s.UpdateAdminArticle(context.Background(), 9, &do.ArticleDO{ID: 3, Title: "Updated", Content: "Body"}),
			s.DeleteAdminArticle(context.Background(), 9, 3),
		} {
			if !contentErrorMatches(err, common.PermissionDeniedErr) {
				t.Fatalf("legacy role=%d err=%v", role, err)
			}
		}
		if r.created != nil || r.updated != nil || r.deletes != 0 || r.reads != 0 {
			t.Fatalf("legacy role=%d reached article repository", role)
		}
	}
}
