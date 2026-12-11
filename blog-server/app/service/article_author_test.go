package service

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/domain/repo"
	domainsvc "blog-server/domain/service"
	"blog-server/infra/model"

	"gorm.io/gorm"
)

// fakeUserRepo 覆盖详情单查与列表批量读取，其余方法测试用不到。
type fakeUserRepo struct {
	repo.UserMysqlRepo
	user  *model.UserModel
	calls int
}

func (f *fakeUserRepo) FindUserByID(_ context.Context, _ uint64) (*model.UserModel, error) {
	f.calls++
	if f.user == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return f.user, nil
}

func (f *fakeUserRepo) FindUsersByIDs(_ context.Context, ids []uint64) ([]*model.UserModel, error) {
	f.calls++
	for _, id := range ids {
		if f.user != nil && f.user.ID == id {
			return []*model.UserModel{f.user}, nil
		}
	}
	return nil, nil
}

// fakeAdminRepo 覆盖详情单查与列表批量读取。
type fakeAdminRepo struct {
	repo.AdminMysqlRepo
	admin *model.AdminModel
}

func (f *fakeAdminRepo) FindAdminByID(_ context.Context, _ uint64) (*model.AdminModel, error) {
	if f.admin == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return f.admin, nil
}

func (f *fakeAdminRepo) FindAdminsByIDs(_ context.Context, ids []uint64) ([]*model.AdminModel, error) {
	for _, id := range ids {
		if f.admin != nil && f.admin.ID == id {
			return []*model.AdminModel{f.admin}, nil
		}
	}
	return nil, nil
}

func newTestArticleAppService(u repo.UserMysqlRepo, a repo.AdminMysqlRepo) *ArticleAppService {
	// resolveAuthor 只依赖 user/admin 领域服务，文章领域服务与缓存置空即可
	return NewArticleAppService(nil, nil, domainsvc.NewUserDomainService(u), domainsvc.NewAdminDomainService(a))
}

func TestResolveAuthor_User(t *testing.T) {
	uRepo := &fakeUserRepo{user: &model.UserModel{ID: 5, NickName: "张三", Avatar: "http://a/5.png", Signature: "热爱写作"}}
	s := newTestArticleAppService(uRepo, &fakeAdminRepo{})

	got := s.resolveAuthor(context.Background(), 5, 0)
	if got == nil {
		t.Fatal("期望返回用户作者，实际为 nil")
	}
	if got.Type != consts.AuthorTypeUser || got.Name != "张三" || got.Avatar != "http://a/5.png" || got.Signature != "热爱写作" {
		t.Fatalf("用户作者信息映射错误: %+v", got)
	}
}

func TestResolveAuthor_Admin(t *testing.T) {
	aRepo := &fakeAdminRepo{admin: &model.AdminModel{ID: 3, AdminName: "管理员A", Avatar: "http://a/3.png", Remark: "站点维护"}}
	s := newTestArticleAppService(&fakeUserRepo{}, aRepo)

	got := s.resolveAuthor(context.Background(), 0, 3)
	if got == nil {
		t.Fatal("期望返回管理员作者，实际为 nil")
	}
	// 管理员名称和头像仍公开，内部备注不能投影到签名。
	if got.Type != consts.AuthorTypeAdmin || got.Name != "管理员A" || got.Avatar != "http://a/3.png" || got.Signature != "" {
		t.Fatalf("管理员作者信息映射错误: %+v", got)
	}
	if aRepo.admin.Remark != "站点维护" {
		t.Fatal("公开投影不应修改后台备注")
	}
}

func TestResolveAuthor_NoneAndMissing(t *testing.T) {
	s := newTestArticleAppService(&fakeUserRepo{}, &fakeAdminRepo{})

	// 无作者引用（user_id/admin_id 均为 0）→ nil
	if got := s.resolveAuthor(context.Background(), 0, 0); got != nil {
		t.Fatalf("无作者引用时应为 nil，实际 %+v", got)
	}
	// 作者已删除 / 查不到 → nil（不影响文章读取）
	if got := s.resolveAuthor(context.Background(), 99, 0); got != nil {
		t.Fatalf("作者查不到时应为 nil，实际 %+v", got)
	}
}

type pageAuthorUsers struct {
	repo.UserMysqlRepo
	users map[uint64]*model.UserModel
	reads int
	ids   []uint64
	err   error
}

func (r *pageAuthorUsers) FindUserByID(context.Context, uint64) (*model.UserModel, error) {
	panic("列表作者不能回退到用户单查")
}

func (r *pageAuthorUsers) FindUsersByIDs(_ context.Context, ids []uint64) ([]*model.UserModel, error) {
	r.reads++
	r.ids = append([]uint64(nil), ids...)
	if r.err != nil {
		return nil, r.err
	}
	var users []*model.UserModel
	for i := len(ids) - 1; i >= 0; i-- {
		if user := r.users[ids[i]]; user != nil {
			users = append(users, user)
		}
	}
	return users, nil
}

type pageAuthorAdmins struct {
	repo.AdminMysqlRepo
	admins map[uint64]*model.AdminModel
	reads  int
	ids    []uint64
	err    error
}

func (r *pageAuthorAdmins) FindAdminByID(context.Context, uint64) (*model.AdminModel, error) {
	panic("列表作者不能回退到管理员单查")
}

func (r *pageAuthorAdmins) FindAdminsByIDs(_ context.Context, ids []uint64) ([]*model.AdminModel, error) {
	r.reads++
	r.ids = append([]uint64(nil), ids...)
	if r.err != nil {
		return nil, r.err
	}
	var admins []*model.AdminModel
	for i := len(ids) - 1; i >= 0; i-- {
		if admin := r.admins[ids[i]]; admin != nil {
			admins = append(admins, admin)
		}
	}
	return admins, nil
}

func TestArticleListAuthorsBatchReadsRemainBoundedAndLive(t *testing.T) {
	s, db, cache := newArticleListCacheFixture()
	for id, ref := range map[uint64]authorRef{
		1: {userID: 9}, 2: {userID: 10}, 3: {adminID: 9},
		4: {userID: 9, adminID: 11}, 5: {userID: 99, adminID: 12}, 6: {adminID: 99},
	} {
		article := db.items[id]
		article.UserID, article.AdminID, article.Status = ref.userID, ref.adminID, consts.ArticleStatusPublished
		db.items[id] = article
	}
	users := &pageAuthorUsers{users: map[uint64]*model.UserModel{
		9:  {ID: 9, NickName: "user-nine", Avatar: "/user-nine.png", Signature: "public-user-signature"},
		10: {ID: 10, NickName: "user-ten"},
	}}
	admins := &pageAuthorAdmins{admins: map[uint64]*model.AdminModel{
		9:  {ID: 9, AdminName: "admin-nine", Avatar: "/admin-nine.png", Remark: "private-admin-remark"},
		11: {ID: 11, AdminName: "unused-admin-eleven"}, 12: {ID: 12, AdminName: "must-not-fallback"},
	}}
	s.userDomainService, s.adminDomainService = domainsvc.NewUserDomainService(users), domainsvc.NewAdminDomainService(admins)
	query := &dto.ArticlePageQuery{PageNum: 1, PageSize: 10}
	check := func(result *dto.PageResult, name, avatar string) {
		t.Helper()
		want := map[uint64]*dto.AuthorInfo{
			1: {Type: consts.AuthorTypeUser, Name: name, Avatar: "/user-nine.png", Signature: "public-user-signature"},
			2: {Type: consts.AuthorTypeUser, Name: "user-ten"},
			3: {Type: consts.AuthorTypeAdmin, Name: "admin-nine", Avatar: avatar},
			4: {Type: consts.AuthorTypeUser, Name: name, Avatar: "/user-nine.png", Signature: "public-user-signature"},
			5: nil, 6: nil,
		}
		for _, row := range articleListRows(t, result) {
			if !reflect.DeepEqual(row["author"], want[row["id"].(uint64)]) {
				t.Fatalf("作者错误：article=%v got=%+v want=%+v", row["id"], row["author"], want[row["id"].(uint64)])
			}
		}
		if len(articleListRows(t, result)) != len(want) {
			t.Fatalf("列表数量错误：%+v", result)
		}
	}
	first, err := s.ListArticleByPage(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	check(first, "user-nine", "/admin-nine.png")
	if users.reads != 1 || admins.reads != 1 || len(users.ids) != 3 || len(admins.ids) != 2 ||
		!slices.Contains(users.ids, uint64(9)) || !slices.Contains(users.ids, uint64(10)) || !slices.Contains(users.ids, uint64(99)) ||
		!slices.Contains(admins.ids, uint64(9)) || !slices.Contains(admins.ids, uint64(99)) {
		t.Fatalf("批量调用错误：users=%d %v admins=%d %v", users.reads, users.ids, admins.reads, admins.ids)
	}
	users.users[9].NickName, admins.admins[9].Avatar = "updated-user-nine", "/updated-admin-nine.png"
	second, err := s.ListArticleByPage(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	check(second, "updated-user-nine", "/updated-admin-nine.png")
	if wide, _ := db.counts(); wide != 1 || users.reads != 2 || admins.reads != 2 {
		t.Fatalf("缓存命中仍应各批量读一次作者：wide=%d users=%d admins=%d", wide, users.reads, admins.reads)
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, raw := range cache.data {
		for _, private := range []string{"user-nine", "public-user-signature", "private-admin-remark", "/admin-nine.png"} {
			if strings.Contains(string(raw), private) {
				t.Fatalf("分页缓存包含作者资料：%s", private)
			}
		}
	}
}

func TestArticlePageAuthorsBatchFailureKeepsOtherIdentity(t *testing.T) {
	for _, failure := range []string{"user", "admin"} {
		t.Run(failure, func(t *testing.T) {
			users := &pageAuthorUsers{users: map[uint64]*model.UserModel{9: {ID: 9, NickName: "user-nine"}}}
			admins := &pageAuthorAdmins{admins: map[uint64]*model.AdminModel{9: {ID: 9, AdminName: "admin-nine", Remark: "private-remark"}}}
			if failure == "user" {
				users.err = errors.New("user database unavailable")
			} else {
				admins.err = errors.New("admin database unavailable")
			}
			authors := newTestArticleAppService(users, admins).resolvePageAuthors(context.Background(), []articleListItem{{UserID: 9}, {AdminID: 9}})
			user, admin := authors[authorRef{userID: 9}], authors[authorRef{adminID: 9}]
			if users.reads != 1 || admins.reads != 1 || (user == nil) != (failure == "user") || (admin == nil) != (failure == "admin") {
				t.Fatalf("一组失败影响另一组：user=%+v admin=%+v reads=%d/%d", user, admin, users.reads, admins.reads)
			}
			if admin != nil && admin.Signature != "" {
				t.Fatalf("管理员备注被公开：%+v", admin)
			}
		})
	}
}

func TestArticlePageAuthorsEmptyGroupsSkipDomain(t *testing.T) {
	ctx := context.Background()
	app := NewArticleAppService(nil, nil, nil, nil)
	if authors := app.resolvePageAuthors(ctx, nil); len(authors) != 0 {
		t.Fatalf("空页不应关联作者：%v", authors)
	}
	if authors := app.resolvePageAuthors(ctx, []articleListItem{{}}); authors[authorRef{}] != nil {
		t.Fatalf("零引用不应关联作者：%v", authors)
	}
	users := &pageAuthorUsers{users: map[uint64]*model.UserModel{1: {ID: 1, NickName: "only-user"}}}
	app.userDomainService = domainsvc.NewUserDomainService(users)
	if authors := app.resolvePageAuthors(ctx, []articleListItem{{UserID: 1}}); authors[authorRef{userID: 1}].Name != "only-user" || users.reads != 1 {
		t.Fatalf("仅用户作者查询错误：%v", authors)
	}
	admins := &pageAuthorAdmins{admins: map[uint64]*model.AdminModel{1: {ID: 1, AdminName: "only-admin"}}}
	app.userDomainService, app.adminDomainService = nil, domainsvc.NewAdminDomainService(admins)
	if authors := app.resolvePageAuthors(ctx, []articleListItem{{AdminID: 1}}); authors[authorRef{adminID: 1}].Name != "only-admin" || admins.reads != 1 {
		t.Fatalf("仅管理员作者查询错误：%v", authors)
	}
}
