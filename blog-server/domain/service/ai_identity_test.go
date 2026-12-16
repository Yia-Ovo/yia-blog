package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"testing"
)

type aiIdentityTestOwner struct{ repo.AdminRoleRepo }

func (aiIdentityTestOwner) OwnerAdminID(context.Context) (uint64, error) { return 1, nil }

func aiTestAdminDomain(admins repo.AdminMysqlRepo) *AdminDomainService {
	domain := NewAdminDomainService(admins)
	domain.ConfigureAuthorization(NewAdminAuthorizationDomainService(admins, aiIdentityTestOwner{}))
	return domain
}

func TestAIRejectsNonOwnerEvenWhenPrivateAllowlisted(t *testing.T) {
	for _, sample := range []struct {
		name string
		id   uint64
		role int
	}{
		{"second legacy super", 2, 0}, {"unknown role", 1, 9}, {"legacy editor", 1, 2}, {"legacy moderator", 1, 3},
	} {
		t.Run(sample.name, func(t *testing.T) {
			admins := aiAdminRepo{admin: &model.AdminModel{ID: sample.id, Role: sample.role, Status: 1}}
			domain := NewAIDomainService(aiTestAdminDomain(admins), do.AIAccessPolicy{
				AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1, 2},
			}, 50)
			if access, err := domain.Access(context.Background(), sample.id); err == nil || access.PrivateKnowledge {
				t.Fatalf("invalid identity received AI access: %+v %v", access, err)
			}
			if access, _, err := domain.BridgeAccess(context.Background(), sample.id); err == nil || access.PrivateKnowledge {
				t.Fatalf("invalid identity received bridge access: %+v %v", access, err)
			}
		})
	}
}

func TestAIAllowlistedOrdinaryAdministratorHasOnlyGeneralAccess(t *testing.T) {
	for _, role := range []int{do.AdminRoleNormal} {
		admins := aiAdminRepo{admin: &model.AdminModel{ID: 1, Role: role, Status: 1}}
		domain := NewAIDomainService(aiTestAdminDomain(admins), do.AIAccessPolicy{
			AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1},
		}, 50)
		access, err := domain.Access(context.Background(), 1)
		if err != nil || access.PrivateKnowledge {
			t.Fatalf("allowlisted role %d lost general access: %+v %v", role, access, err)
		}
		if _, _, err := domain.BridgeAccess(context.Background(), 1); err == nil {
			t.Fatalf("role %d obtained private bridge access", role)
		}
		domain.policy.AllowedAdminIDs = nil
		if _, err := domain.Access(context.Background(), 1); err == nil {
			t.Fatalf("role %d bypassed AI allowlist", role)
		}
	}
}

func TestAvatarRejectsUnknownAndNonOwnerLegacySuper(t *testing.T) {
	for _, sample := range []struct {
		name string
		id   uint64
		role int
	}{
		{"second legacy super", 2, 0}, {"unknown role", 1, 9}, {"legacy editor", 1, 2}, {"legacy moderator", 1, 3},
	} {
		t.Run(sample.name, func(t *testing.T) {
			admins := aiAdminRepo{admin: &model.AdminModel{ID: sample.id, Role: sample.role, Status: 1}}
			domain := NewAvatarDomainService(aiTestAdminDomain(admins), nil)
			if _, err := domain.PrepareAdmin(context.Background(), sample.id, avatarTestPNG(t, 10, 10)); err == nil {
				t.Fatal("invalid identity prepared avatar")
			}
		})
	}
}
