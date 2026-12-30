package repo

import (
	"context"
	"reflect"
	"testing"
	"time"

	"blog-server/domain/do"
	"gorm.io/gorm"
)

func TestDomainCreateAdaptersReflectDatabaseIdentityAndTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name   string
		value  any
		create func(*gorm.DB, any) error
	}{
		{"user", &do.UserDO{NickName: "synthetic-user", Password: "synthetic-hash", Status: 1}, func(db *gorm.DB, value any) error {
			return NewUserMysqlRepo(db).CreateUser(context.Background(), value.(*do.UserDO))
		}},
		{"admin", &do.AdminDO{AdminName: "synthetic-admin", Password: "synthetic-hash", Role: 1, Status: 1, Permissions: []string{"article.read"}, ArticleScope: "all", IsOwner: true}, func(db *gorm.DB, value any) error {
			return NewAdminMysqlRepo(db).CreateAdmin(context.Background(), value.(*do.AdminDO))
		}},
		{"category", &do.CategoryDO{Name: "synthetic-category", Status: 0}, func(db *gorm.DB, value any) error {
			return NewCategoryMysqlRepo(db).CreateCategory(context.Background(), value.(*do.CategoryDO))
		}},
		{"article", &do.ArticleDO{Title: "synthetic-article", Content: "body", CommentStatus: 0}, func(db *gorm.DB, value any) error {
			return NewArticleMysqlRepo(db).CreateArticle(context.Background(), value.(*do.ArticleDO))
		}},
		{"comment", &do.CommentDO{ArticleID: 1, UserID: 2, Content: "synthetic-comment"}, func(db *gorm.DB, value any) error {
			return NewCommentMysqlRepo(db).CreateComment(context.Background(), value.(*do.CommentDO))
		}},
	}
	for _, sample := range cases {
		t.Run(sample.name, func(t *testing.T) {
			db := newSQLTestDB(t)
			captureSQL(t, db, "create", &sqlCapture{rows: 1})
			if err := db.Callback().Create().After("gorm:create").Register("test:generated_identity", func(tx *gorm.DB) {
				if tx.Error != nil {
					return
				}
				value := reflect.ValueOf(tx.Statement.Dest).Elem()
				value.FieldByName("ID").SetUint(77)
				value.FieldByName("CreateAt").Set(reflect.ValueOf(at))
				value.FieldByName("UpdateAt").Set(reflect.ValueOf(at))
			}); err != nil {
				t.Fatal(err)
			}
			if err := sample.create(db, sample.value); err != nil {
				t.Fatal(err)
			}
			value := reflect.ValueOf(sample.value).Elem()
			if value.FieldByName("ID").Uint() != 77 || value.FieldByName("CreateAt").Interface() != at || value.FieldByName("UpdateAt").Interface() != at {
				t.Fatalf("database-created identity/time not reflected: %+v", sample.value)
			}
			if admin, ok := sample.value.(*do.AdminDO); ok && (!admin.IsOwner || admin.ArticleScope != "all" || len(admin.Permissions) != 1) {
				t.Fatal("creating the persistence model erased domain authorization metadata")
			}
		})
	}
}
