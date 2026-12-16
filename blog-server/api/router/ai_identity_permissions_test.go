package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"net/http"
	"testing"
)

func TestAIPrivateRoutesRejectNonOwnerAndUnknownRole(t *testing.T) {
	for _, role := range []int{0, 9} {
		t.Run(string(rune('0'+role)), func(t *testing.T) {
			c, _ := managementHTTPContainer(t)
			c.AdminRepo.(*managementHTTPAdmins).roles = map[uint64]int{10: role}
			domain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{
				AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{9, 10},
			}, 50)
			c.AIApp = appservice.NewAIAppService(domain, nil, nil, nil, true, "", 50)
			token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 10})
			if err != nil {
				t.Fatal(err)
			}
			engine := publicTestEngine(c)
			for _, request := range []struct{ method, path string }{
				{http.MethodGet, "/admin/ai/imports"}, {http.MethodGet, "/admin/ai/workspace"},
				{http.MethodGet, "/admin/ai/bridge"}, {http.MethodPost, "/admin/ai/bridge/pair"},
			} {
				w, code := managementRequest(t, engine, request.method, request.path, consts.AdminTokenKey, token, `{}`)
				if code != common.PermissionDeniedErr.Code {
					t.Fatalf("private route accepted role %d: %s", role, w.Body.String())
				}
			}
		})
	}
}
