package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

type userManagementDomainUsers struct {
	repo.UserMysqlRepo
	user            *model.UserModel
	list            []*do.UserDO
	lookupErr       error
	listErr         error
	writeErr        error
	lookups, lists  int
	writes          int
	writtenID       uint64
	expectedStatus  int
	expectedVersion uint64
	status          int
}

func (r *userManagementDomainUsers) FindUserByID(context.Context, uint64) (*model.UserModel, error) {
	r.lookups++
	return r.user, r.lookupErr
}

func (r *userManagementDomainUsers) ListUsers(context.Context, int, int) ([]*do.UserDO, int64, error) {
	r.lists++
	return r.list, int64(len(r.list)), r.listErr
}

func (r *userManagementDomainUsers) UpdateUserStatus(_ context.Context, id uint64, expectedStatus int, expectedVersion uint64, status int) error {
	r.writes++
	r.writtenID, r.expectedStatus, r.expectedVersion, r.status = id, expectedStatus, expectedVersion, status
	return r.writeErr
}

type userManagementDomainAdmins struct {
	repo.AdminMysqlRepo
	admin *model.AdminModel
	err   error
}

func (r *userManagementDomainAdmins) FindAdminByID(context.Context, uint64) (*model.AdminModel, error) {
	return r.admin, r.err
}

func userManagementDomainPair() (*userManagementDomainUsers, *userManagementDomainAdmins) {
	return &userManagementDomainUsers{user: &model.UserModel{ID: 7, Status: consts.UserStatusEnabled, TokenVersion: 9}},
		&userManagementDomainAdmins{admin: &model.AdminModel{ID: 7, Role: consts.AdminRoleSuper, Status: consts.AdminStatusEnabled}}
}

func userManagementTestDomain(users repo.UserMysqlRepo, admins repo.AdminMysqlRepo) *UserManagementDomainService {
	domain := NewUserManagementDomainService(users, admins)
	domain.ConfigureAuthorization(NewAdminAuthorizationDomainService(admins, contentTestOwner{id: 7}))
	return domain
}

func TestUserManagementDomainRequiresLiveAuthorizedAdmin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*userManagementDomainAdmins)
		id     uint64
		code   int
	}{
		{"super", func(*userManagementDomainAdmins) {}, 7, 0},
		{"normal administrator", func(r *userManagementDomainAdmins) { r.admin.Role = consts.AdminRoleNormal }, 7, 0},
		{"legacy editor", func(r *userManagementDomainAdmins) { r.admin.Role = consts.AdminRoleContentEditor }, 7, common.PermissionDeniedErr.Code},
		{"legacy moderator", func(r *userManagementDomainAdmins) { r.admin.Role = consts.AdminRoleCommentModerator }, 7, common.PermissionDeniedErr.Code},
		{"disabled", func(r *userManagementDomainAdmins) { r.admin.Status = consts.AdminStatusDisabled }, 7, common.PermissionDeniedErr.Code},
		{"deleted", func(r *userManagementDomainAdmins) { r.admin.DeletedAt = gorm.DeletedAt{Valid: true} }, 7, common.PermissionDeniedErr.Code},
		{"missing", func(r *userManagementDomainAdmins) { r.admin = nil }, 7, common.PermissionDeniedErr.Code},
		{"unknown role", func(r *userManagementDomainAdmins) { r.admin.Role = 9 }, 7, common.PermissionDeniedErr.Code},
		{"query error", func(r *userManagementDomainAdmins) { r.err = errors.New("db unavailable") }, 7, common.AdminQueryErr.Code},
		{"no operator", func(*userManagementDomainAdmins) {}, 0, common.PermissionDeniedErr.Code},
	} {
		for _, action := range []string{"list", "status"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				users, admins := userManagementDomainPair()
				tc.change(admins)
				s := userManagementTestDomain(users, admins)
				var err error
				if action == "list" {
					_, _, err = s.ListUsers(context.Background(), tc.id, 1, 10)
				} else {
					_, err = s.UpdateUserStatus(context.Background(), tc.id, 7, consts.UserStatusDisabled)
				}
				assertAdminErrCode(t, err, tc.code)
				if tc.code != 0 && (users.lists != 0 || users.lookups != 0 || users.writes != 0) {
					t.Fatal("unauthorized call reached user repository")
				}
			})
		}
	}
}

func TestUserManagementDomainStatusAndIndependentIDs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		current int
		status  int
		changed bool
	}{
		{"disable same numeric ID", consts.UserStatusEnabled, consts.UserStatusDisabled, true},
		{"enable", consts.UserStatusDisabled, consts.UserStatusEnabled, true},
		{"unlock", consts.UserStatusLocked, consts.UserStatusEnabled, true},
		{"unchanged enabled", consts.UserStatusEnabled, consts.UserStatusEnabled, false},
		{"unchanged disabled", consts.UserStatusDisabled, consts.UserStatusDisabled, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users, admins := userManagementDomainPair()
			users.user.Status = tc.current
			changed, err := userManagementTestDomain(users, admins).UpdateUserStatus(context.Background(), 7, 7, tc.status)
			if err != nil || changed != tc.changed {
				t.Fatalf("changed=%v err=%v", changed, err)
			}
			if tc.changed {
				if users.writes != 1 || users.writtenID != 7 || users.expectedStatus != tc.current || users.expectedVersion != 9 || users.status != tc.status {
					t.Fatalf("snapshot or independent target ID lost: %+v", users)
				}
			} else if users.writes != 0 {
				t.Fatal("repeating a status wrote to the repository")
			}
		})
	}
}

func TestUserManagementDomainRejectsInvalidTargetOrSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*userManagementDomainUsers)
		id     uint64
		status int
		code   int
	}{
		{"missing", func(r *userManagementDomainUsers) { r.user = nil }, 7, 2, common.UserNotFoundErr.Code},
		{"deleted", func(r *userManagementDomainUsers) { r.user.DeletedAt = gorm.DeletedAt{Valid: true} }, 7, 2, common.UserNotFoundErr.Code},
		{"lookup error", func(r *userManagementDomainUsers) { r.lookupErr = errors.New("db unavailable") }, 7, 2, common.UserQueryErr.Code},
		{"invalid current state", func(r *userManagementDomainUsers) { r.user.Status = 9 }, 7, 2, common.UserStatusInvalidErr.Code},
		{"no target", func(*userManagementDomainUsers) {}, 0, 2, common.ParamErr.Code},
		{"admin disabled status is invalid", func(*userManagementDomainUsers) {}, 7, 0, common.ParamErr.Code},
		{"locking is unsupported", func(*userManagementDomainUsers) {}, 7, 3, common.ParamErr.Code},
		{"conflict", func(r *userManagementDomainUsers) { r.writeErr = fmt.Errorf("update: %w", repo.ErrNoRowsAffected) }, 7, 2, common.UserUpdateErr.Code},
		{"write failure", func(r *userManagementDomainUsers) { r.writeErr = errors.New("db unavailable") }, 7, 2, common.UserUpdateErr.Code},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users, admins := userManagementDomainPair()
			tc.change(users)
			changed, err := userManagementTestDomain(users, admins).UpdateUserStatus(context.Background(), 7, tc.id, tc.status)
			assertAdminErrCode(t, err, tc.code)
			if changed || users.writes > 1 || (users.writeErr == nil && users.writes != 0) {
				t.Fatalf("rejected update reported changed=%v writes=%d", changed, users.writes)
			}
		})
	}
}

func TestUserManagementDomainPaginationAndListFailure(t *testing.T) {
	users, admins := userManagementDomainPair()
	s := userManagementTestDomain(users, admins)
	for _, page := range [][2]int{{0, 10}, {1, 0}, {1, 101}, {-1, 10}, {int(^uint(0) >> 1), 100}} {
		_, _, err := s.ListUsers(context.Background(), 7, page[0], page[1])
		assertAdminErrCode(t, err, common.ParamErr.Code)
	}
	if users.lists != 0 {
		t.Fatal("invalid pagination reached the repository")
	}
	users.listErr = errors.New("db unavailable")
	_, _, err := s.ListUsers(context.Background(), 7, 1, 10)
	assertAdminErrCode(t, err, common.UserQueryErr.Code)
}
