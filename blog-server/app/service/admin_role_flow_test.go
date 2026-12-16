package service

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type roleFlowAuditRepo struct {
	repo.AdminRoleRepo
	accounts *adminFlowRepo
	owner    uint64
	err      error
}

func (r *roleFlowAuditRepo) OwnerAdminID(context.Context) (uint64, error) { return r.owner, nil }
func (r *roleFlowAuditRepo) ApplyAdminChange(_ context.Context, change *do.AdminManagementChange) error {
	r.accounts.writes++
	if r.err != nil {
		return r.err
	}
	admin := r.accounts.admins[change.TargetID]
	if change.Role != nil {
		admin.Role = *change.Role
	}
	if change.Status != nil {
		admin.Status = *change.Status
	}
	admin.TokenVersion++
	return nil
}
func roleFlowDomain(accounts *adminFlowRepo, audit *roleFlowAuditRepo) *domainsvc.AdminDomainService {
	s := domainsvc.NewAdminDomainService(accounts)
	s.ConfigureRoleManagement(domainsvc.NewAdminAuthorizationDomainService(accounts, audit), audit)
	return s
}

type staleRoleProfileCache struct {
	adminFlowCache
	reads int
}

func (r *staleRoleProfileCache) GetAdminFromRedis(context.Context, uint64) (*model.AdminModel, error) {
	r.reads++
	return &model.AdminModel{ID: 2, Role: 0, Status: 1}, nil
}

func TestAdminProfileUsesLivePermissionsAndExcludesCredentials(t *testing.T) {
	accounts := &adminFlowRepo{admins: map[uint64]*model.AdminModel{2: {ID: 2, Role: 1, Status: 1, TokenVersion: 9, Password: "private-hash"}}}
	cache := &staleRoleProfileCache{}
	app := NewAdminAppService(roleFlowDomain(accounts, &roleFlowAuditRepo{accounts: accounts, owner: 1}), cache)
	profile, err := app.GetAdminInfo(context.Background(), 2)
	if err != nil || profile.Role != 1 || profile.IsOwner || profile.ArticleScope != "all" || len(profile.Permissions) != 6 || cache.reads != 0 {
		t.Fatalf("profile=%+v cacheReads=%d err=%v", profile, cache.reads, err)
	}
	data, err := json.Marshal(profile)
	if err != nil || strings.Contains(string(data), "private-hash") || strings.Contains(string(data), "token_version") || strings.Contains(string(data), "password") {
		t.Fatalf("secret leaked: %s %v", data, err)
	}
}
func TestAdminStatusAppRevokesOnlyChangedCommittedTarget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		current  int
		auditErr error
		changed  bool
	}{{"change", 1, nil, true}, {"unchanged", 0, nil, false}, {"audit failure", 1, errors.New("audit failed"), false}} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := &adminFlowRepo{admins: map[uint64]*model.AdminModel{1: {ID: 1, Role: 0, Status: 1}, 2: {ID: 2, Role: 1, Status: tc.current, TokenVersion: 9}}}
			cache := &adminFlowCache{}
			app := NewAdminAppService(roleFlowDomain(accounts, &roleFlowAuditRepo{accounts: accounts, owner: 1, err: tc.auditErr}), cache)
			err := app.UpdateAdminStatus(context.Background(), 1, 2, 0)
			if (err != nil) != (tc.auditErr != nil) {
				t.Fatalf("err=%v", err)
			}
			if tc.changed {
				if len(cache.deleted) != 1 || cache.deleted[0] != 2 || len(cache.cleared) != 1 || cache.cleared[0] != 2 || accounts.admins[2].TokenVersion != 10 {
					t.Fatalf("target/session mismatch: %+v %+v", cache, accounts)
				}
			} else if len(cache.deleted) != 0 || len(cache.cleared) != 0 || accounts.admins[2].TokenVersion != 9 {
				t.Fatal("uncommitted or unchanged request revoked session")
			}
		})
	}
}
func TestLegacyAdminAppEntryCannotBypassOwner(t *testing.T) {
	app := NewAdminAppService(nil, nil)
	role := 1
	_, err := app.CreateAdmin(context.Background(), &dto.AdminCreateReq{AdminName: "newadmin", Password: "Password123", Role: &role})
	if errno, ok := err.(common.Errno); !ok || errno.Code != common.PermissionDeniedErr.Code {
		t.Fatalf("legacy create: %v", err)
	}
	_, err = app.ListAdmin(context.Background(), &dto.AdminListReq{Page: 1, PageSize: 10})
	if errno, ok := err.(common.Errno); !ok || errno.Code != common.PermissionDeniedErr.Code {
		t.Fatalf("legacy list: %v", err)
	}
}

func TestAdminProfileRejectsLegacyRolesBeforeUsingStaleCache(t *testing.T) {
	for _, role := range []int{2, 3} {
		accounts := &adminFlowRepo{admins: map[uint64]*model.AdminModel{2: {ID: 2, Role: role, Status: 1}}}
		cache := &staleRoleProfileCache{}
		app := NewAdminAppService(roleFlowDomain(accounts, &roleFlowAuditRepo{accounts: accounts, owner: 1}), cache)
		profile, err := app.GetAdminInfo(context.Background(), 2)
		var errno common.Errno
		if !errors.As(err, &errno) || errno.Code != common.PermissionDeniedErr.Code || profile != nil || cache.reads != 0 {
			t.Fatalf("legacy role=%d profile=%+v cacheReads=%d err=%v", role, profile, cache.reads, err)
		}
	}
}
