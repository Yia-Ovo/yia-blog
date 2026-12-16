package router_test

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	"blog-server/ioc"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type httpAdminRoles struct {
	repo.AdminRoleRepo
	admins  repo.AdminMysqlRepo
	ownerID uint64
	writes  int
}

func (r *httpAdminRoles) OwnerAdminID(context.Context) (uint64, error) { return r.ownerID, nil }

func (r *httpAdminRoles) ApplyAdminChange(ctx context.Context, change *do.AdminManagementChange) error {
	target, err := r.admins.FindAdminByID(ctx, change.TargetID)
	if err != nil {
		return err
	}
	if change.OperatorID != r.ownerID || change.TargetID == r.ownerID || target == nil || target.Role != change.ExpectedRole || target.Status != change.ExpectedStatus || target.TokenVersion != change.ExpectedTokenVersion {
		return repo.ErrNoRowsAffected
	}
	if change.Role != nil {
		target.Role = *change.Role
	}
	if change.Status != nil {
		target.Status = *change.Status
	}
	if change.PasswordHash != nil {
		target.Password = *change.PasswordHash
	}
	target.TokenVersion++
	r.writes++
	return nil
}

func configureHTTPAdminAuthorization(c *ioc.Container, ownerID uint64) {
	roles := &httpAdminRoles{admins: c.AdminRepo, ownerID: ownerID}
	c.AdminAuthorizationDomain = domainservice.NewAdminAuthorizationDomainService(c.AdminRepo, roles)
	c.AdminDomain.ConfigureRoleManagement(c.AdminAuthorizationDomain, roles)
}

func TestUserManagementHTTPFixedRolePermissions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id      uint64
		role    int
		allowed bool
	}{
		{"owner", 9, 0, true}, {"ordinary administrator", 10, 1, true}, {"retired editor", 10, 2, false},
		{"retired moderator", 10, 3, false}, {"non-owner zero role", 10, 0, false}, {"unknown", 10, 88, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, users, admins, _ := accountHTTPContainer(t)
			admins.admins[tc.id].Role = tc.role
			engine, token := publicTestEngine(c), accountHTTPAdminToken(t, tc.id)
			want := common.PermissionDeniedErr.Code
			if tc.allowed {
				want = common.OK.Code
			}
			for _, request := range []struct{ method, path, body string }{
				{http.MethodGet, "/admin/users", ""}, {http.MethodPost, "/admin/users/status", `{"id":9,"status":2}`},
			} {
				w, code := managementRequest(t, engine, request.method, request.path, consts.AdminTokenKey, token, request.body)
				if code != want {
					t.Fatalf("%s code=%d want=%d: %s", request.path, code, want, w.Body.String())
				}
			}
			if tc.allowed {
				if users.writes != 1 || users.user.Status != 2 || users.user.TokenVersion != 5 {
					t.Fatal("allowed role did not disable and revoke user")
				}
			} else if users.writes != 0 {
				t.Fatal("denied role wrote user")
			}
			_, code := managementRequest(t, engine, http.MethodGet, "/admin/list", consts.AdminTokenKey, token, "")
			adminWant := common.PermissionDeniedErr.Code
			if tc.id == 9 {
				adminWant = common.OK.Code
			}
			if code != adminWant {
				t.Fatalf("admin management permission=%d want=%d", code, adminWant)
			}
		})
	}
}

func TestAdminPasswordHTTPChangeRevokesOldTokens(t *testing.T) {
	c, _, admins, _ := accountHTTPContainer(t)
	engine, ownerToken := publicTestEngine(c), accountHTTPAdminToken(t, 9)
	makeToken := func(version uint64) string {
		t.Helper()
		token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 10, TokenVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	before := admins.admins[10].TokenVersion
	token := makeToken(before)
	w, code := managementRequest(t, engine, http.MethodPost, "/admin/resetPWD", consts.AdminTokenKey, ownerToken, `{"id":10,"new_password":"NewPassword123"}`)
	if code != common.OK.Code || admins.admins[10].Role != 1 || admins.admins[10].TokenVersion != before+1 {
		t.Fatalf("password change failed: %s", w.Body.String())
	}
	_, code = managementRequest(t, engine, http.MethodGet, "/admin/users", consts.AdminTokenKey, token, "")
	if code != common.LoginNotLoginErr.Code {
		t.Fatalf("old token survived credential change: %d", code)
	}
	_, code = managementRequest(t, engine, http.MethodGet, "/admin/users", consts.AdminTokenKey, makeToken(before+1), "")
	if code != common.OK.Code {
		t.Fatalf("new ordinary admin token rejected: %d", code)
	}
}

func TestAdminArticleHTTPRoleScope(t *testing.T) {
	for _, role := range []int{0, 1, 2, 3, 88} {
		t.Run(fmt.Sprint(role), func(t *testing.T) {
			c, articles := managementHTTPContainer(t)
			c.AdminRepo.(*managementHTTPAdmins).roles = map[uint64]int{9: role}
			articles.articles = append(articles.articles,
				&model.ArticleModel{ID: 4, AdminID: 8, Content: "foreign-admin-secret"},
				&model.ArticleModel{ID: 5, AdminID: 9, UserID: 7, Content: "mixed-author-secret"})
			token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
			if err != nil {
				t.Fatal(err)
			}
			engine := publicTestEngine(c)
			w, code := managementRequest(t, engine, http.MethodGet, "/article/listAdminArticles?admin_id=8&user_id=7", consts.AdminTokenKey, token, "")
			if role != 0 && role != 1 {
				if code != common.PermissionDeniedErr.Code || strings.Contains(w.Body.String(), "secret") {
					t.Fatalf("retired or unknown role %d leaked articles: %s", role, w.Body.String())
				}
				return
			}
			if code != common.OK.Code {
				t.Fatalf("list failed: %s", w.Body.String())
			}
			var page struct {
				Data struct {
					Total int
					List  []struct {
						ID uint64 `json:"id"`
					}
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			if page.Data.Total != 5 || len(page.Data.List) != 5 || articles.query.AdminID != nil || articles.query.UserID != nil {
				t.Fatalf("ordinary administrator did not receive all-author scope: %s", w.Body.String())
			}
			for _, id := range []int{2, 4, 5} {
				w, code = managementRequest(t, engine, http.MethodGet, fmt.Sprintf("/article/getAdminArticle?id=%d", id), consts.AdminTokenKey, token, "")
				if code != common.OK.Code {
					t.Fatalf("role=%d id=%d failed: %s", role, id, w.Body.String())
				}
			}
		})
	}
}

func TestOrdinaryAdminHTTPWritesAllAuthorsWithoutChangingIdentity(t *testing.T) {
	c, articles := managementHTTPContainer(t)
	c.AdminRepo.(*managementHTTPAdmins).roles = map[uint64]int{9: 1}
	articles.articles = append(articles.articles,
		&model.ArticleModel{ID: 4, AdminID: 10, Title: "other administrator"},
		&model.ArticleModel{ID: 5, AdminID: 9, UserID: 7, Title: "dual author"})
	engine := publicTestEngine(c)
	token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint64{1, 2, 3, 4, 5} {
		target, _ := articles.GetArticleById(context.Background(), id)
		originalUser, originalAdmin := target.UserID, target.AdminID
		before := articles.writes
		body := fmt.Sprintf(`{"id":%d,"title":"edited","content":"body","admin_id":100,"user_id":200}`, id)
		w, code := managementRequest(t, engine, http.MethodPost, "/article/adminUpdateArticle", consts.AdminTokenKey, token, body)
		if code != common.OK.Code || articles.writes != before+1 || target.UserID != originalUser || target.AdminID != originalAdmin {
			t.Fatalf("all-author update changed author identity: %s", w.Body.String())
		}
		w, code = managementRequest(t, engine, http.MethodPost, "/article/adminDeleteArticle", consts.AdminTokenKey, token, fmt.Sprintf(`{"id":%d}`, id))
		remaining, _ := articles.GetArticleById(context.Background(), id)
		if code != common.OK.Code || articles.writes != before+2 || remaining != nil {
			t.Fatalf("all-author delete failed: %s", w.Body.String())
		}
	}
}

func TestRetiredAdminRolesCannotWriteArticles(t *testing.T) {
	for _, role := range []int{2, 3} {
		t.Run(fmt.Sprint(role), func(t *testing.T) {
			c, articles := managementHTTPContainer(t)
			c.AdminRepo.(*managementHTTPAdmins).roles = map[uint64]int{9: role}
			engine := publicTestEngine(c)
			token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
			if err != nil {
				t.Fatal(err)
			}
			for _, request := range []struct{ path, body string }{
				{"/article/adminUpdateArticle", `{"id":3,"title":"edited","content":"body"}`},
				{"/article/adminDeleteArticle", `{"id":3}`},
			} {
				w, code := managementRequest(t, engine, http.MethodPost, request.path, consts.AdminTokenKey, token, request.body)
				if code != common.PermissionDeniedErr.Code || articles.writes != 0 {
					t.Fatalf("retired role wrote article: %s", w.Body.String())
				}
			}
		})
	}
}
