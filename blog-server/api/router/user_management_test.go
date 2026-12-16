package router_test

import (
	"blog-server/api/dto"
	appsvc "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/config"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"blog-server/infra/model"
	"blog-server/ioc"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type accountHTTPUsers struct {
	repo.UserMysqlRepo
	user           *model.UserModel
	page, pageSize int
	writes         int
}

func (r *accountHTTPUsers) FindUserByID(_ context.Context, id uint64) (*model.UserModel, error) {
	if r.user == nil || r.user.ID != id {
		return nil, nil
	}
	return r.user, nil
}

func (r *accountHTTPUsers) ListUsers(_ context.Context, page, pageSize int) ([]*do.UserDO, int64, error) {
	r.page, r.pageSize = page, pageSize
	return []*do.UserDO{{
		ID: r.user.ID, NickName: r.user.NickName, Avatar: r.user.Avatar, Status: r.user.Status,
		CreateAt: r.user.CreateAt, LastLoginAt: r.user.LastLoginAt,
		Password: r.user.Password, TokenVersion: r.user.TokenVersion, Email: r.user.Email,
	}}, 1, nil
}

func (r *accountHTTPUsers) UpdateUserStatus(_ context.Context, id uint64, expectedStatus int, expectedVersion uint64, status int) error {
	if r.user == nil || r.user.ID != id || r.user.Status != expectedStatus || r.user.TokenVersion != expectedVersion {
		return repo.ErrNoRowsAffected
	}
	r.user.Status, r.user.TokenVersion = status, r.user.TokenVersion+1
	r.writes++
	return nil
}

type accountHTTPAdmins struct {
	repo.AdminMysqlRepo
	admins         map[uint64]*model.AdminModel
	page, pageSize int
}

func (r *accountHTTPAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	return r.admins[id], nil
}

func (r *accountHTTPAdmins) ListAdmin(_ context.Context, page, pageSize int) ([]*model.AdminModel, int64, error) {
	r.page, r.pageSize = page, pageSize
	return []*model.AdminModel{r.admins[9], r.admins[10]}, 2, nil
}

func (r *accountHTTPAdmins) UpdateAdminStatus(_ context.Context, id uint64, status int) error {
	admin := r.admins[id]
	if admin == nil || admin.Role != consts.AdminRoleNormal {
		return repo.ErrNoRowsAffected
	}
	admin.Status, admin.TokenVersion = status, admin.TokenVersion+1
	return nil
}

type accountHTTPUserRedis struct {
	repo.UserRedisRepo
	deleted, cleared []uint64
}

func (*accountHTTPUserRedis) IsUserOnlineToken(context.Context, uint64, string) (bool, error) {
	return true, nil
}
func (*accountHTTPUserRedis) IsTokenBlacklisted(context.Context, string) (bool, error) {
	return false, nil
}
func (r *accountHTTPUserRedis) DelUserFromRedis(_ context.Context, id uint64) error {
	r.deleted = append(r.deleted, id)
	return nil
}
func (r *accountHTTPUserRedis) ClearUserAllOnlineToken(_ context.Context, id uint64) error {
	r.cleared = append(r.cleared, id)
	return nil
}

type accountHTTPAdminRedis struct{ repo.AdminRedisRepo }

func (*accountHTTPAdminRedis) IsAdminOnlineToken(context.Context, uint64, string) (bool, error) {
	return true, nil
}
func (*accountHTTPAdminRedis) IsAdminTokenBlacklisted(context.Context, string) (bool, error) {
	return false, nil
}
func (*accountHTTPAdminRedis) DelAdminFromRedis(context.Context, uint64) error        { return nil }
func (*accountHTTPAdminRedis) ClearAdminAllOnlineToken(context.Context, uint64) error { return nil }

func accountHTTPContainer(t *testing.T) (*ioc.Container, *accountHTTPUsers, *accountHTTPAdmins, *accountHTTPUserRedis) {
	t.Helper()
	jwt.Init(&config.GlobalConfig{JWT: config.JWTConfig{CustomSecret: "account-test-user", AdminSecret: "account-test-admin", ExpireHour: time.Hour}})
	created := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	users := &accountHTTPUsers{user: &model.UserModel{
		ID: 9, NickName: "member", Avatar: "avatar.png", Status: consts.UserStatusEnabled,
		TokenVersion: 4, Password: "private-account-hash", Email: "private-account@example.com", CreateAt: created, LastLoginAt: &created,
	}}
	admins := &accountHTTPAdmins{admins: map[uint64]*model.AdminModel{
		9:  {ID: 9, Role: consts.AdminRoleSuper, Status: consts.AdminStatusEnabled, TokenVersion: 2},
		10: {ID: 10, Role: consts.AdminRoleNormal, Status: consts.AdminStatusEnabled, TokenVersion: 2},
	}}
	cache := &accountHTTPUserRedis{}
	c := &ioc.Container{UserRepo: users, AdminRepo: admins, UserRedis: cache, AdminRedis: &accountHTTPAdminRedis{}}
	c.UserManagementDomain = domainsvc.NewUserManagementDomainService(users, admins)
	c.UserManagementApp = appsvc.NewUserManagementAppService(c.UserManagementDomain, cache)
	c.AdminDomain = domainsvc.NewAdminDomainService(admins)
	configureHTTPAdminAuthorization(c, 9)
	c.UserManagementDomain.ConfigureAuthorization(c.AdminAuthorizationDomain)
	c.AdminApp = appsvc.NewAdminAppService(c.AdminDomain, c.AdminRedis)
	previous := ioc.AppContainer
	ioc.AppContainer = c
	t.Cleanup(func() { ioc.AppContainer = previous })
	return c, users, admins, cache
}

func accountHTTPAdminToken(t *testing.T, id uint64) string {
	t.Helper()
	token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: id, TokenVersion: 2})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestUserManagementHTTPAuthPaginationAndFieldAllowlist(t *testing.T) {
	c, users, admins, _ := accountHTTPContainer(t)
	engine := publicTestEngine(c)
	superToken, normalToken := accountHTTPAdminToken(t, 9), accountHTTPAdminToken(t, 10)
	userToken, err := jwt.GenerateUserToken(&dto.UserBaseDTO{ID: 9, TokenVersion: 4})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, header, token string
		want                int
	}{
		{"guest", "", "", common.LoginNotLoginErr.Code},
		{"user header", consts.UserTokenKey, userToken, common.LoginNotLoginErr.Code},
		{"user token as admin", consts.AdminTokenKey, userToken, common.AuthErr.Code},
		{"operations admin", consts.AdminTokenKey, normalToken, common.OK.Code},
		{"super admin", consts.AdminTokenKey, superToken, common.OK.Code},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, code := managementRequest(t, engine, http.MethodGet, "/admin/users", tc.header, tc.token, "")
			if code != tc.want {
				t.Fatalf("code=%d want=%d: %s", code, tc.want, w.Body.String())
			}
			if code == common.OK.Code {
				var body struct {
					Data struct {
						List                  []map[string]json.RawMessage
						Total, Page, PageSize int
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				// page_size 使用 JSON tag 显式读取，验证默认值和投影。
				var page dto.UserManagementListResp
				var envelope struct{ Data json.RawMessage }
				if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(envelope.Data, &page); err != nil {
					t.Fatal(err)
				}
				if len(body.Data.List) != 1 || len(body.Data.List[0]) != 6 || page.Total != 1 || page.Page != 1 || page.PageSize != 10 || users.page != 1 || users.pageSize != 10 {
					t.Fatalf("wrong default pagination or fields: %s", w.Body.String())
				}
				for _, field := range []string{"id", "nick_name", "avatar", "status", "create_at", "last_login_at"} {
					if _, exists := body.Data.List[0][field]; !exists {
						t.Fatalf("missing field %s", field)
					}
				}
			}
			for _, private := range []string{"private-account", "password", "token_version", "email"} {
				if strings.Contains(w.Body.String(), private) {
					t.Fatalf("private field exposed: %s", w.Body.String())
				}
			}
		})
	}
	for _, query := range []string{"?page=0", "?page=-1", "?page_size=0", "?page_size=101", "?page=no"} {
		_, code := managementRequest(t, engine, http.MethodGet, "/admin/users"+query, consts.AdminTokenKey, superToken, "")
		if code != common.ParamErr.Code {
			t.Fatalf("invalid query %s accepted: %d", query, code)
		}
	}
	admins.admins[9].Status = consts.AdminStatusDisabled
	_, code := managementRequest(t, engine, http.MethodGet, "/admin/users", consts.AdminTokenKey, superToken, "")
	if code != common.PermissionDeniedErr.Code {
		t.Fatalf("disabled super accepted: %d", code)
	}
}

func TestUserManagementHTTPStatusRevokesOldUserToken(t *testing.T) {
	c, users, admins, cache := accountHTTPContainer(t)
	engine, superToken := publicTestEngine(c), accountHTTPAdminToken(t, 9)
	userToken, err := jwt.GenerateUserToken(&dto.UserBaseDTO{ID: 9, TokenVersion: 4})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"id":9}`, `{"id":9,"status":0}`, `{"id":9,"status":3}`, `{"id":0,"status":2}`} {
		_, code := managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, superToken, body)
		if code != common.ParamErr.Code {
			t.Fatalf("invalid status accepted: %s code=%d", body, code)
		}
	}
	_, code := managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, superToken, `{"id":999,"status":2}`)
	if code != common.UserNotFoundErr.Code {
		t.Fatalf("missing target accepted: %d", code)
	}
	admins.admins[10].Role = consts.AdminRoleContentEditor
	_, code = managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, accountHTTPAdminToken(t, 10), `{"id":9,"status":2}`)
	if code != common.PermissionDeniedErr.Code || users.writes != 0 {
		t.Fatal("content editor changed user state")
	}
	// 目标用户与超管同为 ID 9；客户端指定 operator_id 不改变真实操作者。
	_, code = managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, superToken, `{"id":9,"status":2,"operator_id":10}`)
	if code != common.OK.Code || users.user.Status != 2 || users.user.TokenVersion != 5 || users.writes != 1 || len(cache.deleted) != 1 || cache.deleted[0] != 9 || len(cache.cleared) != 1 || cache.cleared[0] != 9 {
		t.Fatal("disable failed to update and revoke the target")
	}
	_, code = managementRequest(t, engine, http.MethodGet, "/user/getInfo", consts.UserTokenKey, userToken, "")
	if code != common.PermissionDeniedErr.Code {
		t.Fatalf("disabled user's token accepted: %d", code)
	}
	_, code = managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, superToken, `{"id":9,"status":2}`)
	if code != common.OK.Code || users.writes != 1 || len(cache.deleted) != 1 || len(cache.cleared) != 1 {
		t.Fatal("repeating status invalidated a session")
	}
	_, code = managementRequest(t, engine, http.MethodPost, "/admin/users/status", consts.AdminTokenKey, superToken, `{"id":9,"status":1}`)
	if code != common.OK.Code || users.user.Status != 1 || users.user.TokenVersion != 6 {
		t.Fatal("user was not enabled")
	}
	_, code = managementRequest(t, engine, http.MethodGet, "/user/getInfo", consts.UserTokenKey, userToken, "")
	if code != common.LoginNotLoginErr.Code {
		t.Fatalf("old token revived after enable: %d", code)
	}
}

func TestAdminManagementHTTPDefaultPaginationAndZeroStatus(t *testing.T) {
	c, _, admins, _ := accountHTTPContainer(t)
	engine, token := publicTestEngine(c), accountHTTPAdminToken(t, 9)
	w, code := managementRequest(t, engine, http.MethodGet, "/admin/list", consts.AdminTokenKey, token, "")
	var body struct{ Data dto.AdminListResp }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if code != common.OK.Code || body.Data.Page != 1 || body.Data.PageSize != 10 || admins.page != 1 || admins.pageSize != 10 {
		t.Fatalf("admin defaults missing: %s", w.Body.String())
	}
	_, code = managementRequest(t, engine, http.MethodPost, "/admin/updateStatus", consts.AdminTokenKey, token, `{"id":10,"status":0}`)
	if code != common.OK.Code || admins.admins[10].Status != consts.AdminStatusDisabled || admins.admins[10].TokenVersion != 3 {
		t.Fatal("explicit zero status failed to disable normal admin")
	}
}
