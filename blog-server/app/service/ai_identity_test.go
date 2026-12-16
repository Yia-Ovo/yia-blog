package service

import (
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
)

type aiIdentityTestOwner struct{ repo.AdminRoleRepo }

func (aiIdentityTestOwner) OwnerAdminID(context.Context) (uint64, error) { return 1, nil }

func appAITestAdminDomain(admins repo.AdminMysqlRepo) *domainservice.AdminDomainService {
	domain := domainservice.NewAdminDomainService(admins)
	domain.ConfigureAuthorization(domainservice.NewAdminAuthorizationDomainService(admins, aiIdentityTestOwner{}))
	return domain
}
