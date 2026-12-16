package service

import (
	"blog-server/common/consts"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"blog-server/infra/model"
	"context"
	"errors"
	"testing"
)

type userManagementFlowUsers struct {
	repo.UserMysqlRepo
	status   int
	writeErr error
	writes   int
}

func (r *userManagementFlowUsers) FindUserByID(_ context.Context, id uint64) (*model.UserModel, error) {
	return &model.UserModel{ID: id, Status: r.status, TokenVersion: 9}, nil
}

func (r *userManagementFlowUsers) UpdateUserStatus(context.Context, uint64, int, uint64, int) error {
	r.writes++
	return r.writeErr
}

type userManagementFlowAdmins struct{ repo.AdminMysqlRepo }

func (*userManagementFlowAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	return &model.AdminModel{ID: id, Role: consts.AdminRoleNormal, Status: consts.AdminStatusEnabled}, nil
}

type userManagementFlowCache struct {
	repo.UserRedisRepo
	deleted, cleared []uint64
	err              error
}

func (r *userManagementFlowCache) DelUserFromRedis(_ context.Context, id uint64) error {
	r.deleted = append(r.deleted, id)
	return r.err
}

func (r *userManagementFlowCache) ClearUserAllOnlineToken(_ context.Context, id uint64) error {
	r.cleared = append(r.cleared, id)
	return r.err
}

func TestUserManagementAppInvalidatesOnlyChangedTarget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		current  int
		writeErr error
		cacheErr error
		changed  bool
	}{
		{"disable", consts.UserStatusEnabled, nil, nil, true},
		{"unchanged", consts.UserStatusDisabled, nil, nil, false},
		{"conflict", consts.UserStatusEnabled, repo.ErrNoRowsAffected, nil, false},
		{"write failure", consts.UserStatusEnabled, errors.New("db unavailable"), nil, false},
		{"cache failure after DB update", consts.UserStatusEnabled, nil, errors.New("redis unavailable"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := &userManagementFlowUsers{status: tc.current, writeErr: tc.writeErr}
			cache := &userManagementFlowCache{err: tc.cacheErr}
			s := NewUserManagementAppService(domainsvc.NewUserManagementDomainService(users, &userManagementFlowAdmins{}), cache)
			err := s.UpdateUserStatus(context.Background(), UpdateUserStatusCommand{OperatorID: 7, UserID: 7, Status: consts.UserStatusDisabled})
			if (err != nil) != (tc.writeErr != nil) {
				t.Fatalf("unexpected status result: %v", err)
			}
			if tc.changed {
				if len(cache.deleted) != 1 || cache.deleted[0] != 7 || len(cache.cleared) != 1 || cache.cleared[0] != 7 {
					t.Fatalf("wrong cache/session target: deleted=%v cleared=%v", cache.deleted, cache.cleared)
				}
			} else if len(cache.deleted) != 0 || len(cache.cleared) != 0 {
				t.Fatal("unchanged or failed update invalidated a session")
			}
		})
	}
}
