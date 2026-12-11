package repo

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"
)

type authorBatchSQLLookup struct {
	name string
	run  func(context.Context, *gorm.DB, []uint64) error
}

func authorBatchSQLLookups() []authorBatchSQLLookup {
	return []authorBatchSQLLookup{
		{"users", func(ctx context.Context, db *gorm.DB, ids []uint64) error {
			_, err := NewUserMysqlRepo(db).FindUsersByIDs(ctx, ids)
			return err
		}},
		{"admins", func(ctx context.Context, db *gorm.DB, ids []uint64) error {
			_, err := NewAdminMysqlRepo(db).FindAdminsByIDs(ctx, ids)
			return err
		}},
	}
}

func TestAuthorBatchSQLUsesOneScopedQuery(t *testing.T) {
	for _, lookup := range authorBatchSQLLookups() {
		t.Run(lookup.name, func(t *testing.T) {
			db := newSQLTestDB(t)
			captured := &sqlCapture{}
			captureSQL(t, db, "query", captured)
			if err := lookup.run(context.Background(), db, []uint64{5, 7}); err != nil {
				t.Fatal(err)
			}
			sql := strings.ToLower(captured.sql)
			if captured.calls != 1 || !strings.Contains(sql, "id in (?,?)") || !strings.Contains(sql, "deleted_at") || !strings.Contains(sql, "is null") || !reflect.DeepEqual(captured.args, []interface{}{uint64(5), uint64(7)}) {
				t.Fatalf("批量查询缺失ID或软删除约束: calls=%d sql=%s args=%v", captured.calls, captured.sql, captured.args)
			}
			_, where, ok := strings.Cut(sql, " where ")
			if !ok || strings.Contains(where, "status") || strings.Contains(where, "limit") || strings.Contains(sql, "count(") {
				t.Fatalf("作者批量读取引入额外状态过滤或单条限制: %s", captured.sql)
			}
		})
	}
}

func TestAuthorBatchSQLEmptyIDsSkipQuery(t *testing.T) {
	for _, lookup := range authorBatchSQLLookups() {
		t.Run(lookup.name, func(t *testing.T) {
			db := newSQLTestDB(t)
			captured := &sqlCapture{}
			captureSQL(t, db, "query", captured)
			for _, ids := range [][]uint64{nil, {}} {
				if err := lookup.run(context.Background(), db, ids); err != nil || captured.calls != 0 {
					t.Fatalf("空作者组触发SQL: calls=%d sql=%s err=%v", captured.calls, captured.sql, err)
				}
			}
		})
	}
}

func TestAuthorBatchSQLPropagatesFailure(t *testing.T) {
	dbErr := errors.New("batch lookup unavailable")
	for _, lookup := range authorBatchSQLLookups() {
		t.Run(lookup.name, func(t *testing.T) {
			db := newSQLTestDB(t)
			captured := &sqlCapture{err: dbErr}
			captureSQL(t, db, "query", captured)
			if err := lookup.run(context.Background(), db, []uint64{5, 7}); !errors.Is(err, dbErr) || captured.calls != 1 {
				t.Fatalf("批量查询故障未原样返回: calls=%d err=%v", captured.calls, err)
			}
		})
	}
}
