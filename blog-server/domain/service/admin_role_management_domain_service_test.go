package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"testing"
)

type adminRoleTestRepo struct {
	repo.AdminRoleRepo
	ownerID  uint64
	ownerErr error
	admins   *adminSecurityRepo
	changes  []*do.AdminManagementChange
	created  []*do.AdminDO
}

func (r *adminRoleTestRepo) OwnerAdminID(context.Context) (uint64, error) {
	return r.ownerID, r.ownerErr
}
func (r *adminRoleTestRepo) ApplyAdminChange(_ context.Context, change *do.AdminManagementChange) error {
	r.changes = append(r.changes, change)
	r.admins.writes++
	r.admins.writtenID = change.TargetID
	if r.admins.writeErr != nil {
		return r.admins.writeErr
	}
	if change.Role != nil {
		r.admins.role = *change.Role
	}
	if change.Status != nil {
		r.admins.status = *change.Status
	}
	if change.PasswordHash != nil {
		r.admins.resetHash = *change.PasswordHash
	}
	return nil
}
func (r *adminRoleTestRepo) CreateManagedAdmin(_ context.Context, _ uint64, admin *do.AdminDO) error {
	r.created = append(r.created, admin)
	admin.ID = 8
	return r.admins.writeErr
}

func configuredAdminDomain(r *adminSecurityRepo) *AdminDomainService {
	roles := &adminRoleTestRepo{ownerID: 1, admins: r}
	s := NewAdminDomainService(r)
	s.ConfigureRoleManagement(NewAdminAuthorizationDomainService(r, roles), roles)
	return s
}

func TestFixedRolesAndOwnerMembershipAreAuthoritative(t *testing.T) {
	for _, tc := range []struct {
		name       string
		role       int
		owner      uint64
		permission string
		allowed    bool
		scope      string
	}{
		{"owner", 0, 1, "admins.roles", true, "all"},
		{"unbound owner", 0, 0, "admins.roles", false, ""},
		{"second old super", 0, 2, "article.write", false, ""},
		{"normal article read", 1, 1, "article.read", true, "all"},
		{"normal article write", 1, 1, "article.write", true, "all"},
		{"normal comment review", 1, 1, "comment.review", true, "all"},
		{"normal category management", 1, 1, "category.manage", true, "all"},
		{"normal user read", 1, 1, "users.read", true, "all"},
		{"normal user status", 1, 1, "users.status", true, "all"},
		{"normal cannot grant", 1, 1, "admins.roles", false, ""},
		{"normal cannot create administrator", 1, 1, "admins.create", false, ""},
		{"normal cannot manage administrator status", 1, 1, "admins.status", false, ""},
		{"normal cannot reset administrator password", 1, 1, "admins.password", false, ""},
		{"normal cannot read administrators", 1, 1, "admins.read", false, ""},
		{"normal cannot read audit", 1, 1, "audit.read", false, ""},
		{"legacy editor cannot write", 2, 1, "article.write", false, ""},
		{"legacy editor cannot review", 2, 1, "comment.review", false, ""},
		{"legacy moderator cannot review", 3, 1, "comment.review", false, ""},
		{"legacy moderator cannot write", 3, 1, "article.write", false, ""},
		{"unknown role", 9, 1, "article.read", false, ""},
		{"unknown permission", 0, 1, "unknown", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := adminPair()
			r.admins[1].Role = tc.role
			roles := &adminRoleTestRepo{ownerID: tc.owner, admins: r}
			auth := NewAdminAuthorizationDomainService(r, roles)
			role, err := auth.AuthorizedRole(context.Background(), 1, tc.permission)
			if (err == nil) != tc.allowed {
				t.Fatalf("role=%d err=%v", role, err)
			}
			if tc.allowed && do.AdminArticleScope(role) != tc.scope {
				t.Fatalf("scope=%s", do.AdminArticleScope(role))
			}
		})
	}
}

func TestManagedStatusUsesExpectedSnapshot(t *testing.T) {
	r := adminPair()
	r.admins[2].TokenVersion = 12
	s := configuredAdminDomain(r)
	changed, err := s.UpdateManagedAdminStatus(context.Background(), 1, 2, 0)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	roles := s.roles.(*adminRoleTestRepo)
	change := roles.changes[0]
	if change.ExpectedRole != 1 || change.ExpectedStatus != 1 || change.ExpectedTokenVersion != 12 || change.Role != nil || change.Status == nil || *change.Status != 0 {
		t.Fatalf("snapshot lost: %+v", change)
	}
}

func TestRoleChangeOnlyAcceptsUnifiedAdministrator(t *testing.T) {
	r := adminPair()
	s := configuredAdminDomain(r)
	changed, err := s.UpdateAdminRole(context.Background(), 1, 2, do.AdminRoleNormal)
	if err != nil || changed {
		t.Fatalf("same role changed=%v err=%v", changed, err)
	}
	for _, role := range []int{0, 2, 3, -1, 4, 99} {
		_, err = s.UpdateAdminRole(context.Background(), 1, 2, role)
		assertAdminErrCode(t, err, common.AdminRoleInvalidErr.Code)
	}
	for _, legacyRole := range []int{2, 3} {
		r.admins[2].Role = legacyRole
		_, err = s.UpdateAdminRole(context.Background(), 1, 2, do.AdminRoleNormal)
		assertAdminErrCode(t, err, common.PermissionDeniedErr.Code)
	}
	if len(s.roles.(*adminRoleTestRepo).changes) != 0 {
		t.Fatal("unchanged or legacy role reached audit write")
	}
}

func TestManagedCreateRequiresOwnerAndNeverCreatesOwner(t *testing.T) {
	r := adminPair()
	s := configuredAdminDomain(r)
	for _, role := range []int{1} {
		admin, err := s.CreateManagedAdmin(context.Background(), 1, "newadmin", "Password123", role)
		if err != nil || admin.ID != 8 || admin.Role != role {
			t.Fatalf("create role=%d: %+v %v", role, admin, err)
		}
	}
	for _, role := range []int{0, 2, 3, -1, 4} {
		_, err := s.CreateManagedAdmin(context.Background(), 1, "newadmin", "Password123", role)
		assertAdminErrCode(t, err, common.AdminRoleInvalidErr.Code)
	}
	_, err := s.CreateManagedAdmin(context.Background(), 2, "newadmin", "Password123", 1)
	assertAdminErrCode(t, err, common.PermissionDeniedErr.Code)
	_, err = s.CreateAdmin(context.Background(), "newadmin", "Password123", 1)
	assertAdminErrCode(t, err, common.PermissionDeniedErr.Code)
}

func TestAdminStatusUnchangedDoesNotAuditOrRevoke(t *testing.T) {
	r := adminPair()
	s := configuredAdminDomain(r)
	changed, err := s.UpdateManagedAdminStatus(context.Background(), 1, 2, 1)
	if err != nil || changed || r.writes != 0 {
		t.Fatalf("changed=%v writes=%d err=%v", changed, r.writes, err)
	}
}

func TestAdminProfileIncludesValidatedAccessAndRejectsUnboundOwner(t *testing.T) {
	r := adminPair()
	s := configuredAdminDomain(r)
	admin, err := s.GetAdminProfile(context.Background(), 1)
	if err != nil || !admin.IsOwner || admin.ArticleScope != "all" || len(admin.Permissions) != 12 {
		t.Fatalf("profile=%+v err=%v", admin, err)
	}
	s.roles.(*adminRoleTestRepo).ownerID = 2
	_, err = s.GetAdminProfile(context.Background(), 1)
	assertAdminErrCode(t, err, common.PermissionDeniedErr.Code)
}

type changingRoleAdminRepo struct {
	repo.AdminMysqlRepo
	reads int
}

func (r *changingRoleAdminRepo) FindAdminByID(context.Context, uint64) (*model.AdminModel, error) {
	r.reads++
	role := do.AdminRoleNormal
	if r.reads > 1 {
		role = do.AdminRoleEditor
	}
	return &model.AdminModel{ID: 5, Role: role, Status: 1}, nil
}
func TestAuthorizedRoleReadsOneSnapshot(t *testing.T) {
	r := &changingRoleAdminRepo{}
	role, err := NewAdminAuthorizationDomainService(r, nil).AuthorizedRole(context.Background(), 5, "article.write")
	if err != nil || role != 1 || r.reads != 1 {
		t.Fatalf("role=%d reads=%d err=%v", role, r.reads, err)
	}
}

func TestOwnerRepositoryFailureDeniesAuthorization(t *testing.T) {
	r := adminPair()
	roles := &adminRoleTestRepo{ownerErr: errors.New("owner store down")}
	err := NewAdminAuthorizationDomainService(r, roles).RequirePermission(context.Background(), 1, "article.read")
	assertAdminErrCode(t, err, common.AdminQueryErr.Code)
}

func TestSelfServiceCannotBypassOwnerOrRoleValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		role   int
		status int
		owner  uint64
	}{{"second legacy owner", 0, 1, 2}, {"unknown role", 9, 1, 1}, {"legacy editor", 2, 1, 1}, {"legacy moderator", 3, 1, 1}, {"disabled normal", 1, 0, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			r := adminPair()
			r.admins[1].Role = tc.role
			r.admins[1].Status = tc.status
			s := configuredAdminDomain(r)
			s.roles.(*adminRoleTestRepo).ownerID = tc.owner
			email := "next@example.com"
			assertAdminErrCode(t, s.UpdateAdminInfo(context.Background(), 1, &do.AdminInfoUpdate{Email: &email}), common.PermissionDeniedErr.Code)
			assertAdminErrCode(t, s.UpdatePWD(context.Background(), 1, "New12345", "Old12345"), common.PermissionDeniedErr.Code)
			if r.writes != 0 {
				t.Fatal("unauthorized self-service reached write")
			}
		})
	}
}

func TestAllEnabledFixedRolesCanMaintainOwnProfile(t *testing.T) {
	for _, role := range []int{0, 1} {
		r := adminPair()
		r.admins[1].Role = role
		s := configuredAdminDomain(r)
		email := "next@example.com"
		if err := s.UpdateAdminInfo(context.Background(), 1, &do.AdminInfoUpdate{Email: &email}); err != nil {
			t.Fatalf("role=%d err=%v", role, err)
		}
	}
}

func TestLoginCannotIssueIdentityForUnknownOrUnboundOwner(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []int{0, 2, 3, 9} {
		r := adminPair()
		r.admins[1].Role = role
		r.admins[1].Password = string(hash)
		r.nameResult = r.admins[1]
		s := configuredAdminDomain(r)
		s.roles.(*adminRoleTestRepo).ownerID = 2
		identity, err := s.Login(context.Background(), "owner", "Password123")
		assertAdminErrCode(t, err, common.PermissionDeniedErr.Code)
		if identity != nil || r.loginAt != nil {
			t.Fatal("invalid role obtained login identity")
		}
	}
}
