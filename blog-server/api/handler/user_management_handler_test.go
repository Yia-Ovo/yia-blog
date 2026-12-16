package handler

import (
	"blog-server/common"
	"blog-server/common/consts"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAccountManagementHandlersFallbackForUnexpectedErrors(t *testing.T) {
	for _, write := range []func(*gin.Context, error){writeUserManagementError, writeAdminManagementError} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		write(c, errors.New("private internal error"))
		var body struct{ Code int }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != common.ServerErr.Code {
			t.Fatalf("unexpected error fallback: %s", w.Body.String())
		}
	}
}

func TestUserManagementHandlerRequiresTypedIdentity(t *testing.T) {
	for _, identity := range []interface{}{nil, "7", uint64(0)} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		if identity != nil {
			c.Set(consts.AdminIDKey, identity)
		}
		id, ok := userManagementOperatorID(c)
		var body struct{ Code int }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || ok || id != 0 || body.Code != common.LoginNotLoginErr.Code {
			t.Fatalf("invalid identity passed: %s", w.Body.String())
		}
	}
}
