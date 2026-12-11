package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
)

type batchDomainUsers struct {
	repo.UserMysqlRepo
	users []*model.UserModel
	err   error
	ids   []uint64
	calls int
}

func (r *batchDomainUsers) FindUsersByIDs(_ context.Context, ids []uint64) ([]*model.UserModel, error) {
	r.calls++
	r.ids = append([]uint64(nil), ids...)
	return r.users, r.err
}

func (*batchDomainUsers) FindUserByID(context.Context, uint64) (*model.UserModel, error) {
	panic("批量用户查询不能回退为单条查询")
}

type batchDomainAdmins struct {
	repo.AdminMysqlRepo
	admins []*model.AdminModel
	err    error
	ids    []uint64
	calls  int
}

func (r *batchDomainAdmins) FindAdminsByIDs(_ context.Context, ids []uint64) ([]*model.AdminModel, error) {
	r.calls++
	r.ids = append([]uint64(nil), ids...)
	return r.admins, r.err
}

func (*batchDomainAdmins) FindAdminByID(context.Context, uint64) (*model.AdminModel, error) {
	panic("批量管理员查询不能回退为单条查询")
}

func TestAuthorBatchDomainEmptyIDsSkipRepository(t *testing.T) {
	users, admins := &batchDomainUsers{}, &batchDomainAdmins{}
	for _, ids := range [][]uint64{nil, {}} {
		gotUsers, userErr := NewUserDomainService(users).FindUsersByIDs(context.Background(), ids)
		gotAdmins, adminErr := NewAdminDomainService(admins).FindAdminsByIDs(context.Background(), ids)
		if userErr != nil || adminErr != nil || len(gotUsers) != 0 || len(gotAdmins) != 0 || users.calls != 0 || admins.calls != 0 {
			t.Fatalf("空作者组触发读取: users=%v admins=%v calls=%d/%d errors=%v/%v", gotUsers, gotAdmins, users.calls, admins.calls, userErr, adminErr)
		}
	}
}

func TestAuthorBatchDomainUsersMapByIDAndPreserveFields(t *testing.T) {
	at := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	r := &batchDomainUsers{users: []*model.UserModel{
		{ID: 7, NickName: "后返回作者", Status: 2},
		nil,
		{},
		{ID: 5, NickName: "公开作者", Avatar: "/avatar.png", Signature: "公开签名", Password: "hash-fixture", Gender: 1, Status: 1, TokenVersion: 8, Email: "fixture@example.invalid", LastLoginAt: &at, CreateAt: at, UpdateAt: at},
	}}
	ids := []uint64{5, 7, 9}
	got, err := NewUserDomainService(r).FindUsersByIDs(context.Background(), ids)
	want := &do.UserDO{ID: 5, NickName: "公开作者", Avatar: "/avatar.png", Signature: "公开签名", Password: "hash-fixture", Gender: 1, Status: 1, TokenVersion: 8, Email: "fixture@example.invalid", LastLoginAt: &at, CreateAt: at, UpdateAt: at}
	if err != nil || r.calls != 1 || !reflect.DeepEqual(r.ids, ids) || len(got) != 2 || !reflect.DeepEqual(got[5], want) || got[7] == nil || got[7].NickName != "后返回作者" || got[7].Status != 2 {
		t.Fatalf("用户批量映射不完整: got=%+v calls=%d ids=%v err=%v", got, r.calls, r.ids, err)
	}
	if _, exists := got[9]; exists {
		t.Fatal("缺失用户不应伪造作者资料")
	}
}

func TestAuthorBatchDomainAdminsMapByIDAndPreserveFields(t *testing.T) {
	at := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	r := &batchDomainAdmins{admins: []*model.AdminModel{
		{ID: 7, AdminName: "后返回管理员", Status: 0},
		nil,
		{},
		{ID: 5, AdminName: "站长", Avatar: "/admin.png", Remark: "内部备注保留在领域对象", Password: "hash-fixture", Role: 0, Status: 1, TokenVersion: 8, Email: "fixture@example.invalid", LastLoginAt: &at, CreateAt: at, UpdateAt: at},
	}}
	ids := []uint64{5, 7, 9}
	got, err := NewAdminDomainService(r).FindAdminsByIDs(context.Background(), ids)
	want := &do.AdminDO{ID: 5, AdminName: "站长", Avatar: "/admin.png", Remark: "内部备注保留在领域对象", Password: "hash-fixture", Role: 0, Status: 1, TokenVersion: 8, Email: "fixture@example.invalid", LastLoginAt: &at, CreateAt: at, UpdateAt: at}
	if err != nil || r.calls != 1 || !reflect.DeepEqual(r.ids, ids) || len(got) != 2 || !reflect.DeepEqual(got[5], want) || got[7] == nil || got[7].AdminName != "后返回管理员" || got[7].Status != 0 {
		t.Fatalf("管理员批量映射不完整: got=%+v calls=%d ids=%v err=%v", got, r.calls, r.ids, err)
	}
	if _, exists := got[9]; exists {
		t.Fatal("缺失管理员不应伪造作者资料")
	}
}

func TestAuthorBatchDomainErrorsRemainQueryErrors(t *testing.T) {
	dbErr := errors.New("batch database unavailable")
	users := &batchDomainUsers{users: []*model.UserModel{{ID: 5}}, err: dbErr}
	admins := &batchDomainAdmins{admins: []*model.AdminModel{{ID: 5}}, err: dbErr}
	gotUsers, userErr := NewUserDomainService(users).FindUsersByIDs(context.Background(), []uint64{5, 9})
	gotAdmins, adminErr := NewAdminDomainService(admins).FindAdminsByIDs(context.Background(), []uint64{5, 9})
	userCode, userOK := userErr.(common.Errno)
	adminCode, adminOK := adminErr.(common.Errno)
	if len(gotUsers) != 0 || !userOK || userCode.Code != common.UserQueryErr.Code || userCode.Msg != common.UserQueryErr.Msg || users.calls != 1 {
		t.Fatalf("用户故障丢失查询错误语义: result=%+v calls=%d err=%v", gotUsers, users.calls, userErr)
	}
	if len(gotAdmins) != 0 || !adminOK || adminCode.Code != common.AdminQueryErr.Code || adminCode.Msg != common.AdminQueryErr.Msg || !strings.Contains(adminCode.ErrMsg, dbErr.Error()) || admins.calls != 1 {
		t.Fatalf("管理员故障丢失查询错误语义: result=%+v calls=%d err=%v", gotAdmins, admins.calls, adminErr)
	}
}
