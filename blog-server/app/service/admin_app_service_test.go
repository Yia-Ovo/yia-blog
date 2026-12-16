package service

import (
	"context"
	"errors"
	"testing"

	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"blog-server/infra/model"
)

type adminFlowRepo struct {
	repo.AdminMysqlRepo
	admins   map[uint64]*model.AdminModel
	writeErr error
	writes   int
	info     *do.AdminInfoUpdate
}

func (r *adminFlowRepo) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	return r.admins[id], nil
}

func (r *adminFlowRepo) ChangeAdminRole(_ context.Context, _ uint64, _ int) error {
	r.writes++
	return r.writeErr
}

func (r *adminFlowRepo) UpdateAdminInfo(_ context.Context, _ uint64, info *do.AdminInfoUpdate) error {
	r.writes++
	r.info = info
	return r.writeErr
}

type adminFlowCache struct {
	repo.AdminRedisRepo
	deleted []uint64
	cleared []uint64
	setIDs  []uint64
	cached  *model.AdminModel
}

type adminFlowRoles struct {
	repo.AdminRoleRepo
	admins *adminFlowRepo
}

func (r adminFlowRoles) OwnerAdminID(context.Context) (uint64, error) { return 1, nil }
func (r adminFlowRoles) ApplyAdminChange(context.Context, *do.AdminManagementChange) error {
	r.admins.writes++
	return r.admins.writeErr
}
func configuredAdminFlow(r *adminFlowRepo) *domainsvc.AdminDomainService {
	roles := adminFlowRoles{admins: r}
	domain := domainsvc.NewAdminDomainService(r)
	domain.ConfigureRoleManagement(domainsvc.NewAdminAuthorizationDomainService(r, roles), roles)
	return domain
}

func (r *adminFlowCache) GetAdminFromRedis(_ context.Context, _ uint64) (*model.AdminModel, error) {
	return nil, repo.ErrCacheMiss
}

func (r *adminFlowCache) DelAdminFromRedis(_ context.Context, id uint64) error {
	r.deleted = append(r.deleted, id)
	return nil
}

func (r *adminFlowCache) ClearAdminAllOnlineToken(_ context.Context, id uint64) error {
	r.cleared = append(r.cleared, id)
	return nil
}

func (r *adminFlowCache) SetAdminToRedis(_ context.Context, id uint64, admin *model.AdminModel) error {
	r.setIDs = append(r.setIDs, id)
	r.cached = admin
	return nil
}

func TestAdminRoleRejectsLegacyOrUnchangedWithoutRevoking(t *testing.T) {
	for _, tc := range []struct {
		name string
		role int
		code int
	}{
		{"unchanged normal", do.AdminRoleNormal, 0},
		{"legacy editor", do.AdminRoleEditor, common.AdminRoleInvalidErr.Code},
		{"legacy moderator", do.AdminRoleModerator, common.AdminRoleInvalidErr.Code},
		{"owner", do.AdminRoleOwner, common.AdminRoleInvalidErr.Code},
		{"unknown", 99, common.AdminRoleInvalidErr.Code},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &adminFlowRepo{admins: map[uint64]*model.AdminModel{
				1: {ID: 1, Role: consts.AdminRoleSuper, Status: consts.AdminStatusEnabled},
				2: {ID: 2, Role: consts.AdminRoleNormal, Status: consts.AdminStatusEnabled},
			}}
			cache := &adminFlowCache{}
			s := NewAdminAppService(configuredAdminFlow(r), cache)
			err := s.UpdateAdminRole(context.Background(), 1, &dto.AdminUpdateRoleReq{ID: 2, Role: &tc.role})
			var errno common.Errno
			if tc.code == 0 && err != nil || tc.code != 0 && (!errors.As(err, &errno) || errno.Code != tc.code) {
				t.Fatalf("unexpected error: %v", err)
			}
			if r.writes != 0 || len(cache.deleted) != 0 || len(cache.cleared) != 0 {
				t.Fatal("rejected or unchanged role request wrote or revoked a session")
			}
		})
	}
}

func TestAdminRoleOmittedIsNotPromotion(t *testing.T) {
	s := NewAdminAppService(nil, nil)
	err := s.UpdateAdminRole(context.Background(), 1, &dto.AdminUpdateRoleReq{ID: 2})
	var errno common.Errno
	if !errors.As(err, &errno) || errno.Code != common.ParamErr.Code {
		t.Fatalf("omitted role must fail before domain: %v", err)
	}
}

func TestAdminInfoDoesNotFlattenPointersOrClearSessions(t *testing.T) {
	empty := ""
	r := &adminFlowRepo{admins: map[uint64]*model.AdminModel{
		1: {ID: 1, Role: consts.AdminRoleSuper, Status: consts.AdminStatusEnabled},
	}}
	cache := &adminFlowCache{}
	s := NewAdminAppService(configuredAdminFlow(r), cache)
	_, err := s.UpdateAdminInfo(context.Background(), 1, &dto.AdminUpdateInfoReq{Email: &empty, Avatar: &empty, Remark: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if r.info == nil || r.info.AdminName != nil || r.info.Email == nil || *r.info.Email != "" ||
		r.info.Avatar == nil || r.info.Remark == nil {
		t.Fatalf("submitted pointer state was lost: %+v", r.info)
	}
	if len(cache.deleted) != 1 || cache.deleted[0] != 1 || len(cache.cleared) != 0 {
		t.Fatalf("profile cache/session invalidation: deleted=%v, cleared=%v", cache.deleted, cache.cleared)
	}
}

func TestAdminInfoMissingDoesNotReadStaleAuthorizationCache(t *testing.T) {
	cache := &adminFlowCache{}
	s := NewAdminAppService(configuredAdminFlow(&adminFlowRepo{}), cache)
	info, err := s.GetAdminInfo(context.Background(), 99)
	var errno common.Errno
	if !errors.As(err, &errno) || errno.Code != common.AdminNotFoundErr.Code || info != nil {
		t.Fatalf("missing admin = %+v, %v", info, err)
	}
	if len(cache.setIDs) != 1 || cache.setIDs[0] != 99 || cache.cached != nil {
		t.Fatal("missing identity did not preserve the empty-cache placeholder")
	}
}
