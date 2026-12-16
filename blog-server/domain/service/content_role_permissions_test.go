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

type roleCategoryRepo struct {
	repo.CategoryMysqlRepo
	writes int
}

func (r *roleCategoryRepo) CreateCategory(context.Context, *model.CategoryModel) error {
	r.writes++
	return nil
}

func TestContentDomainFixedRolePermissions(t *testing.T) {
	ctx := context.Background()
	for _, role := range []int{0, 1, 2, 3, 9} {
		t.Run(fmt.Sprint(role), func(t *testing.T) {
			admins := contentTestAdminDomain(&contentTestAdmins{admin: &model.AdminModel{ID: 9, Role: role, Status: 1}})
			categories := &roleCategoryRepo{}
			err := NewCategoryDomainService(categories, admins).CreateCategoryByAdmin(ctx, 9, &do.CategoryCreate{Name: "role category"})
			categoryAllowed := role == 0 || role == 1
			if (err == nil) != categoryAllowed || (categories.writes == 1) != categoryAllowed {
				t.Fatalf("category role=%d writes=%d err=%v", role, categories.writes, err)
			}
			if !categoryAllowed && !contentErrorMatches(err, common.PermissionDeniedErr) {
				t.Fatalf("wrong category denial: %v", err)
			}
			comments := &moderationTestRepo{comment: &model.CommentModel{ID: 3, ArticleID: 11, Content: "original", Status: 0}}
			moderation := NewCommentModerationDomainService(NewCommentDomainService(comments, nil), admins, comments)
			_, err = moderation.ReviewComment(ctx, 9, &do.CommentReview{CommentID: 3, ExpectedContent: "original", ExpectedStatus: 0, Status: 1})
			commentAllowed := role == 0 || role == 1
			if (err == nil) != commentAllowed || (comments.writes == 1) != commentAllowed {
				t.Fatalf("comment role=%d writes=%d err=%v", role, comments.writes, err)
			}
			if !commentAllowed && !contentErrorMatches(err, common.PermissionDeniedErr) {
				t.Fatalf("wrong comment denial: %v", err)
			}
			_, err = NewArticleImageDomainService(admins, nil).PrepareAdmin(ctx, 9, avatarTestPNG(t, 10, 10))
			imageAllowed := role == 0 || role == 1
			if (err == nil) != imageAllowed {
				t.Fatalf("article image role=%d err=%v", role, err)
			}
		})
	}
}

func TestArticleScopeUsesOneAuthorizedRoleSnapshot(t *testing.T) {
	admins := &changingRoleAdminRepo{}
	domain := NewAdminDomainService(admins)
	domain.ConfigureAuthorization(NewAdminAuthorizationDomainService(admins, nil))
	articles := &managedArticleTestRepo{}
	s := NewArticleManagementDomainService(NewArticleDomainService(articles), nil, domain)
	_, _, err := s.ListAdminArticles(context.Background(), 5, &do.ArticleQuery{})
	if err != nil || admins.reads != 1 || articles.query.AdminID != nil || articles.query.UserID != nil {
		t.Fatalf("role snapshot expanded scope: reads=%d query=%+v err=%v", admins.reads, articles.query, err)
	}
}
