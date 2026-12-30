package convert

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"blog-server/domain/do"
	"blog-server/infra/model"
	"gorm.io/gorm"
)

// The boundary refactor must preserve every existing Model field and its cache JSON.
func TestStorageModelRoundTripPreservesFieldsAndCacheEncoding(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 123000000, time.UTC)
	deleted := gorm.DeletedAt{Time: at, Valid: true}
	user := &model.UserModel{ID: 7, NickName: "原文用户", Password: "synthetic-hash", Avatar: "avatar", Gender: 2,
		Status: 3, TokenVersion: 9, LastLoginAt: &at, CreateAt: at, UpdateAt: at, DeletedAt: deleted, Signature: "签名", Email: "user@example.test"}
	admin := &model.AdminModel{ID: 8, AdminName: "admin", Password: "synthetic-hash", Avatar: "avatar", Role: 1,
		Status: 1, TokenVersion: 4, LastLoginAt: &at, CreateAt: at, UpdateAt: at, DeletedAt: deleted, Email: "admin@example.test", Remark: "备注"}
	category := &model.CategoryModel{ID: 9, Name: "分类", Sort: 0, Status: 0, CreateAt: at, UpdateAt: at, DeletedAt: deleted}
	comment := &model.CommentModel{ID: 10, UserID: 7, AdminID: 0, ArticleID: 11, ParentID: 4, Nickname: "用户", Email: "user@example.test",
		Avatar: "avatar", Content: "完整评论", IP: "127.0.0.1", UserAgent: "synthetic-agent", Status: 1, Likes: 5, CreateAt: at, UpdateAt: at, DeletedAt: deleted}
	article := &model.ArticleModel{ID: 11, UserID: 7, AdminID: 0, Title: "标题", Cover: "cover", Summary: "摘要", Content: "完整文章",
		CategoryID: 9, TagIDs: "1,2", Status: 1, Sort: 0, Views: 5, Likes: 2, Comments: 1, IsTop: 1,
		CommentStatus: 0, PublishAt: &at, CreateAt: at, UpdateAt: at, DeletedAt: deleted, CommentContext: []model.CommentModel{*comment}}
	cases := []struct {
		name          string
		before, after any
	}{
		{"user", user, UserDOToModel(UserModelToDO(user))},
		{"admin", admin, AdminDOToModel(AdminModelToDO(admin))},
		{"category", category, CategoryDOToModel(CategoryModelToDO(category))},
		{"comment", comment, CommentDOToModel(CommentModelToDO(comment))},
		{"article", article, ArticleDOToModel(ArticleModelToDO(article))},
	}
	for _, sample := range cases {
		t.Run(sample.name, func(t *testing.T) {
			if !reflect.DeepEqual(sample.before, sample.after) {
				t.Fatalf("storage fields changed: before=%+v after=%+v", sample.before, sample.after)
			}
			oldJSON, err := json.Marshal(sample.before)
			if err != nil {
				t.Fatal(err)
			}
			newJSON, err := json.Marshal(sample.after)
			if err != nil {
				t.Fatal(err)
			}
			if string(oldJSON) != string(newJSON) {
				t.Fatalf("legacy cache bytes changed: before=%s after=%s", oldJSON, newJSON)
			}
		})
	}
}

func TestNullableTimeUsesLegacySoftDeleteJSON(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, value := range []gorm.DeletedAt{{}, {Time: at, Valid: true}} {
		expected, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := json.Marshal(do.NullableTime{Time: value.Time, Valid: value.Valid})
		if err != nil {
			t.Fatal(err)
		}
		if string(actual) != string(expected) {
			t.Fatalf("JSON changed: %s != %s", actual, expected)
		}
		var decoded do.NullableTime
		if err := json.Unmarshal(expected, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Valid != value.Valid || (value.Valid && !decoded.Time.Equal(value.Time)) {
			t.Fatalf("legacy JSON did not decode: %s -> %+v", expected, decoded)
		}
	}
}

func TestStorageListAdaptersPreserveNilAndEmpty(t *testing.T) {
	if ArticleModelValuesToDOs(nil) != nil || ArticleDOValuesToModels(nil) != nil || UserModelsToDOs(nil) != nil {
		t.Fatal("nil list changed into an empty list")
	}
	if got := ArticleModelValuesToDOs([]model.ArticleModel{}); got == nil || len(got) != 0 {
		t.Fatalf("empty list changed: %#v", got)
	}
	if got := ArticleDOValuesToModels([]do.ArticleDO{}); got == nil || len(got) != 0 {
		t.Fatalf("empty list changed: %#v", got)
	}
	if got := ArticleDOToModel(ArticleModelToDO(&model.ArticleModel{CommentContext: []model.CommentModel{}})); got.CommentContext == nil {
		t.Fatal("empty association changed into nil")
	}
	if UserModelToDO(nil) != nil || UserDOToModel(nil) != nil || AdminModelToDO(nil) != nil || CategoryDOToModel(nil) != nil || CommentModelToDO(nil) != nil {
		t.Fatal("nil object boundary changed")
	}
}
