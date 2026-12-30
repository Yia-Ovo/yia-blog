package service

import (
	do "blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
)

type appContentAdmins struct {
	domainrepo.AdminMysqlRepo
	role int
}

func (r appContentAdmins) FindAdminByID(context.Context, uint64) (*do.AdminDO, error) {
	return &do.AdminDO{ID: 9, Status: 1, Role: r.role}, nil
}

type appContentOwner struct{ domainrepo.AdminRoleRepo }

func (appContentOwner) OwnerAdminID(context.Context) (uint64, error) { return 9, nil }
func appContentAdminDomain(role int) *domainservice.AdminDomainService {
	r := appContentAdmins{role: role}
	s := domainservice.NewAdminDomainService(r)
	s.ConfigureAuthorization(domainservice.NewAdminAuthorizationDomainService(r, appContentOwner{}))
	return s
}
