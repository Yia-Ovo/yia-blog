package handler

import (
	"blog-server/common"
	"blog-server/common/consts"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAdminManagementHandlersRequireTrustedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, action := range []string{"create", "list", "audits"} {
		for _, identity := range []interface{}{nil, "1", uint64(0)} {
			t.Run(action, func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				if identity != nil {
					c.Set(consts.AdminIDKey, identity)
				}
				if action == "create" {
					c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"admin_name":"newadmin","password":"Password123","role":1,"operator_id":1}`))
					c.Request.Header.Set("Content-Type", "application/json")
				} else {
					c.Request = httptest.NewRequest("GET", "/?page=1&page_size=10", nil)
				}
				h := NewAdminHandler(nil)
				switch action {
				case "create":
					h.CreateAdmin(c)
				case "list":
					h.ListAdmin(c)
				case "audits":
					h.ListAdminRoleAudits(c)
				}
				var body struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != common.LoginNotLoginErr.Code {
					t.Fatalf("identity=%v response=%s", identity, w.Body.String())
				}
			})
		}
	}
}

func TestAdminRoleHTTPBindingNeverAcceptsOwnerOrUnknownRole(t *testing.T) {
	for _, role := range []string{"0", "2", "3", "4", "-1", "null"} {
		for _, action := range []string{"create", "role"} {
			t.Run(action+role, func(t *testing.T) {
				payload := `{"id":2,"role":` + role + `}`
				if action == "create" {
					payload = `{"admin_name":"newadmin","password":"Password123","role":` + role + `}`
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", "/", strings.NewReader(payload))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Set(consts.AdminIDKey, uint64(1))
				h := NewAdminHandler(nil)
				if action == "create" {
					h.CreateAdmin(c)
				} else {
					h.UpdateAdminRole(c)
				}
				var body struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != common.ParamErr.Code {
					t.Fatalf("response=%s", w.Body.String())
				}
			})
		}
	}
}
