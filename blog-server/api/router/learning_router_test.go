package router_test

import (
	"blog-server/api/dto"
	app "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"testing"
)

func TestLearningRoutesRejectAnonymousAndNormalAdmin(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.LearningApp = app.NewLearningAppService(nil, nil, nil)
	engine := publicTestEngine(c)
	token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ method, path string }{{"GET", "/admin/learning/documents"}, {"GET", "/admin/learning/document?id=bad"}, {"POST", "/admin/learning/progress"}} {
		for _, credential := range []string{"", token} {
			w, code := managementRequest(t, engine, v.method, v.path, consts.AdminTokenKey, credential, `{}`)
			if code != common.LoginNotLoginErr.Code && code != common.PermissionDeniedErr.Code && code != 401 {
				t.Fatalf("route passed: %s", w.Body.String())
			}
		}
	}
}
