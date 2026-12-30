package service

import (
	appcommand "blog-server/app/command"
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"testing"
)

type registrationFlowRepo struct {
	repo.UserMysqlRepo
	existing                   *do.UserDO
	lookupErr, createErr       error
	lookups, creates, pwdReads int
}

func (r *registrationFlowRepo) FindUserByNickname(context.Context, string) (*do.UserDO, error) {
	r.lookups++
	return r.existing, r.lookupErr
}

func (r *registrationFlowRepo) CreateUser(context.Context, *do.UserDO) error {
	r.creates++
	return r.createErr
}

func (r *registrationFlowRepo) FindUserByID(context.Context, uint64) (*do.UserDO, error) {
	r.pwdReads++
	return nil, errors.New("unexpected user lookup")
}

func TestRegistrationValidationKeepsOriginalOrderAndSingleLookup(t *testing.T) {
	for _, test := range []struct {
		name, password, message string
		existing                *do.UserDO
		lookupErr, createErr    error
		code, lookups, creates  int
	}{
		{"password-first", "bad", "密码长度必须为 6-20 位", &do.UserDO{ID: 7}, nil, nil, common.UserNewPasswordInvalidErr.Code, 0, 0},
		{"occupied", "password9", "该昵称已被占用", &do.UserDO{ID: 7}, nil, nil, common.UserExistErr.Code, 1, 0},
		{"new", "password9", "", nil, nil, nil, 0, 1, 1},
		{"zero-id-is-missing", "password9", "", &do.UserDO{}, nil, nil, 0, 1, 1},
		{"legacy-query-error-create-wrapper", "password9", "注册失败，请稍后重试", nil, errors.New("synthetic lookup failure"), errors.New("synthetic create failure"), common.UserCreateErr.Code, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := &registrationFlowRepo{existing: test.existing, lookupErr: test.lookupErr, createErr: test.createErr}
			app := NewUserAppService(domainservice.NewUserDomainService(r), nil)
			err := app.Register(context.Background(), &appcommand.UserRegisterCommand{NickName: "reader", Password: test.password})
			if test.code == 0 {
				if err != nil {
					t.Fatal(err)
				}
			} else if errno, ok := err.(common.Errno); !ok || errno.Code != test.code || errno.Msg != test.message {
				t.Fatalf("registration feedback changed: %#v", err)
			}
			if r.lookups != test.lookups || r.creates != test.creates {
				t.Fatalf("unexpected repository work: lookup=%d create=%d", r.lookups, r.creates)
			}
		})
	}
}

type invalidAdminFlowRepo struct {
	repo.AdminMysqlRepo
	reads int
}

func (r *invalidAdminFlowRepo) FindAdminByID(context.Context, uint64) (*do.AdminDO, error) {
	r.reads++
	return nil, errors.New("unexpected admin lookup")
}

func TestPasswordAndEmailValidationRemainBeforeRepositoryReads(t *testing.T) {
	users := &registrationFlowRepo{}
	userApp := NewUserAppService(domainservice.NewUserDomainService(users), nil)
	err := userApp.UpdatePWD(context.Background(), 0, &appcommand.UserUpdatePasswordCommand{NewPassword: "bad"})
	if errno, ok := err.(common.Errno); !ok || errno.Code != common.UserNewPasswordInvalidErr.Code || users.pwdReads != 0 {
		t.Fatalf("user password validation moved after storage: %v", err)
	}
	admins := &invalidAdminFlowRepo{}
	adminApp := NewAdminAppService(domainservice.NewAdminDomainService(admins), nil)
	err = adminApp.UpdatePWD(context.Background(), 0, &appcommand.AdminUpdatePasswordCommand{NewPassword: "bad"})
	if errno, ok := err.(common.Errno); !ok || errno.Code != common.UserNewPasswordInvalidErr.Code || admins.reads != 0 {
		t.Fatalf("admin password validation moved after storage: %v", err)
	}
	badEmail, emptyName := "invalid-email", ""
	_, err = adminApp.UpdateAdminInfo(context.Background(), 9, &appcommand.AdminUpdateInfoCommand{Email: &badEmail, AdminName: &emptyName})
	if errno, ok := err.(common.Errno); !ok || errno.Code != common.ParamErr.Code || errno.Msg != "邮箱格式不正确" || admins.reads != 0 {
		t.Fatalf("email validation priority changed: %v", err)
	}
}
