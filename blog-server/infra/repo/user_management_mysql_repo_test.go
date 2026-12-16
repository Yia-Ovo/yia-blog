package repo

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"blog-server/common/consts"
	domainrepo "blog-server/domain/repo"
	"blog-server/infra/model"

	"gorm.io/gorm"
)

func TestUserManagementListSQLLimitsAccountFieldsAndPagination(t *testing.T) {
	db := newSQLTestDB(t)
	var statements []string
	var arguments [][]interface{}
	created := time.Date(2026, 12, 14, 1, 2, 3, 0, time.UTC)
	if err := db.Callback().Query().After("gorm:query").Register("test:user_management_list", func(tx *gorm.DB) {
		statements = append(statements, tx.Statement.SQL.String())
		arguments = append(arguments, append([]interface{}(nil), tx.Statement.Vars...))
		switch dest := tx.Statement.Dest.(type) {
		case *int64:
			*dest = 11
		case *[]*model.UserModel:
			*dest = []*model.UserModel{{
				ID: 7, NickName: "member", Avatar: "avatar.png", Status: consts.UserStatusEnabled,
				CreateAt: created, LastLoginAt: &created, Password: "private-hash", TokenVersion: 9, Email: "private@example.com",
			}}
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	list, total, err := NewUserMysqlRepo(db).ListUsers(context.Background(), 2, 10)
	if err != nil || total != 11 || len(list) != 1 {
		t.Fatalf("list=%+v total=%d err=%v", list, total, err)
	}
	if len(statements) != 2 || !strings.Contains(statements[0], "count(*)") {
		t.Fatalf("missing count query: %v", statements)
	}
	for _, statement := range statements {
		if !strings.Contains(statement, "`user`.`deleted_at` IS NULL") {
			t.Fatalf("deleted account can enter list: %s", statement)
		}
	}
	query := statements[1]
	selectSQL, _, ok := strings.Cut(query, " FROM ")
	if !ok {
		t.Fatalf("missing SELECT: %s", query)
	}
	for _, column := range []string{"id", "nick_name", "avatar", "status", "create_at", "last_login_at"} {
		if !strings.Contains(selectSQL, "`"+column+"`") {
			t.Fatalf("missing list column %s: %s", column, query)
		}
	}
	for _, private := range []string{"password", "token_version", "email", "signature", "gender"} {
		if strings.Contains(selectSQL, private) {
			t.Fatalf("private column %s selected: %s", private, query)
		}
	}
	if !strings.Contains(query, "ORDER BY id DESC LIMIT ? OFFSET ?") || len(arguments[1]) != 2 || arguments[1][0] != 10 || arguments[1][1] != 10 {
		t.Fatalf("unstable order or wrong pagination: %s %v", query, arguments[1])
	}
	user := list[0]
	if user.ID != 7 || user.NickName != "member" || user.Status != consts.UserStatusEnabled || !user.CreateAt.Equal(created) || user.LastLoginAt == nil || !user.LastLoginAt.Equal(created) {
		t.Fatalf("list fields changed: %+v", user)
	}
	if user.Password != "" || user.TokenVersion != 0 || user.Email != "" {
		t.Fatalf("private account data entered list result: %+v", user)
	}
}

func TestUserManagementListPropagatesDatabaseFailure(t *testing.T) {
	for _, failedQuery := range []int{1, 2} {
		db := newSQLTestDB(t)
		dbErr := errors.New("database unavailable")
		calls := 0
		if err := db.Callback().Query().After("gorm:query").Register("test:user_management_failure", func(tx *gorm.DB) {
			calls++
			if calls == failedQuery {
				tx.AddError(dbErr)
			}
		}); err != nil {
			t.Fatal(err)
		}
		list, total, err := NewUserMysqlRepo(db).ListUsers(context.Background(), 1, 10)
		if !errors.Is(err, dbErr) || list != nil || total != 0 || calls != failedQuery {
			t.Fatalf("failure query=%d list=%+v total=%d calls=%d err=%v", failedQuery, list, total, calls, err)
		}
	}
}

func TestUserManagementStatusSQLGuardsSnapshotAndRevokesTokens(t *testing.T) {
	dbErr := errors.New("database unavailable")
	for _, tc := range []struct {
		name string
		rows int64
		err  error
		want error
	}{
		{name: "updated", rows: 1},
		{name: "conflict", want: domainrepo.ErrNoRowsAffected},
		{name: "failure", err: dbErr, want: dbErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newSQLTestDB(t)
			captured := &sqlCapture{rows: tc.rows, err: tc.err}
			captureSQL(t, db, "update", captured)
			err := NewUserMysqlRepo(db).UpdateUserStatus(context.Background(), 7, consts.UserStatusEnabled, 9, consts.UserStatusDisabled)
			if !errors.Is(err, tc.want) {
				t.Fatalf("update returned %v, want %v", err, tc.want)
			}
			set, where, ok := strings.Cut(captured.sql, " WHERE ")
			if !ok || !strings.Contains(where, "id = ? AND status = ? AND token_version = ?") || !strings.Contains(where, "`user`.`deleted_at` IS NULL") {
				t.Fatalf("missing snapshot/deletion guard: %s", captured.sql)
			}
			if !strings.Contains(set, "`status`=?") || !strings.Contains(set, "`token_version`=token_version + ?") || !strings.Contains(set, "`update_at`=?") {
				t.Fatalf("status update does not revoke old tokens atomically: %s", captured.sql)
			}
			for _, column := range []string{"password", "email", "nick_name", "avatar", "create_at", "last_login_at"} {
				if strings.Contains(set, column) {
					t.Fatalf("unrelated account column %s changed: %s", column, captured.sql)
				}
			}
			if len(captured.args) != 6 || captured.args[0] != consts.UserStatusDisabled || captured.args[1] != 1 || captured.args[3] != uint64(7) || captured.args[4] != consts.UserStatusEnabled || captured.args[5] != uint64(9) {
				t.Fatalf("snapshot/target values lost: %v", captured.args)
			}
		})
	}
}
