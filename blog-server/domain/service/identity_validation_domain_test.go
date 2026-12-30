package service

import (
	"context"
	"errors"
	"testing"

	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"golang.org/x/crypto/bcrypt"
)

type registrationIdentityRepo struct {
	repo.UserMysqlRepo
	user                *do.UserDO
	queryErr, createErr error
	queries, creates    int
	created             *do.UserDO
}

func (r *registrationIdentityRepo) FindUserByNickname(context.Context, string) (*do.UserDO, error) {
	r.queries++
	return r.user, r.queryErr
}

func (r *registrationIdentityRepo) CreateUser(_ context.Context, user *do.UserDO) error {
	r.creates++
	copy := *user
	r.created = &copy
	return r.createErr
}

func TestUserRegistrationEnforcesExistingRulesAtDomainEntry(t *testing.T) {
	for _, sample := range []struct {
		name, password      string
		user                *do.UserDO
		queryErr, createErr error
		queries, creates    int
		want                common.Errno
	}{
		{name: "format precedes duplicate lookup", password: "letters-only", user: &do.UserDO{ID: 9}, want: common.UserNewPasswordInvalidErr},
		{name: "empty password", want: common.UserNewPasswordInvalidErr},
		{name: "duplicate nickname", password: "Valid1234", user: &do.UserDO{ID: 9}, queries: 1, want: common.UserExistErr},
		{name: "available nickname", password: "Valid1234", queries: 1, creates: 1},
		{name: "legacy lookup failure still attempts creation", password: "Valid1234", queryErr: errors.New("synthetic query failure"), queries: 1, creates: 1},
		{name: "creation failure", password: "Valid1234", createErr: errors.New("synthetic create failure"), queries: 1, creates: 1, want: common.UserCreateErr},
	} {
		t.Run(sample.name, func(t *testing.T) {
			store := &registrationIdentityRepo{user: sample.user, queryErr: sample.queryErr, createErr: sample.createErr}
			err := NewUserDomainService(store).Register(context.Background(), "synthetic-user", sample.password)
			assertAdminErrCode(t, err, sample.want.Code)
			if store.queries != sample.queries || store.creates != sample.creates {
				t.Fatalf("rule order/lookup count changed: queries=%d creates=%d", store.queries, store.creates)
			}
			if sample.want.Code == common.UserExistErr.Code {
				var errno common.Errno
				if !errors.As(err, &errno) || errno.Msg != "该昵称已被占用" {
					t.Fatalf("duplicate feedback changed: %v", err)
				}
			}
			if store.created != nil && bcrypt.CompareHashAndPassword([]byte(store.created.Password), []byte(sample.password)) != nil {
				t.Fatal("registration did not preserve the existing password hash path")
			}
		})
	}
}

func TestPasswordChangeRulesCannotBeBypassedThroughDomain(t *testing.T) {
	for _, password := range []string{"", "short", "letters-only", "12345678", "Old12345"} {
		t.Run(password, func(t *testing.T) {
			// Nil repositories would panic if the former App-only checks were bypassed.
			user := NewUserDomainService(nil)
			admin := NewAdminDomainService(nil)
			assertAdminErrCode(t, user.UpdatePWD(context.Background(), 7, password, "Old12345"), common.UserNewPasswordInvalidErr.Code)
			assertAdminErrCode(t, admin.UpdatePWD(context.Background(), 1, password, "Old12345"), common.UserNewPasswordInvalidErr.Code)
		})
	}
	if err := NewUserDomainService(nil).ValidatePasswordChange("Old12345", "New12345"); err != nil {
		t.Fatal(err)
	}
	if err := NewAdminDomainService(nil).ValidatePasswordChange("Old12345", "New12345"); err != nil {
		t.Fatal(err)
	}
}

func TestAdminEmailRulesAndClearSemanticsAtDomainEntry(t *testing.T) {
	badEmail, emptyName, emptyEmail := "invalid-email", "", ""
	service := NewAdminDomainService(nil)
	err := service.UpdateAdminInfo(context.Background(), 1, &do.AdminInfoUpdate{Email: &badEmail, AdminName: &emptyName})
	var errno common.Errno
	if !errors.As(err, &errno) || errno.Code != common.ParamErr.Code || errno.Msg != "邮箱格式不正确" {
		t.Fatalf("email/name validation order changed: %v", err)
	}
	if err := service.ValidateEmailUpdate(nil); err != nil {
		t.Fatal(err)
	}
	if err := service.ValidateEmailUpdate(&emptyEmail); err != nil {
		t.Fatal(err)
	}
	store := adminPair()
	if err := configuredAdminDomain(store).UpdateAdminInfo(context.Background(), 1, &do.AdminInfoUpdate{Email: &emptyEmail}); err != nil {
		t.Fatal(err)
	}
	if store.info == nil || store.info.Email != &emptyEmail {
		t.Fatal("explicit empty email was lost")
	}
}
