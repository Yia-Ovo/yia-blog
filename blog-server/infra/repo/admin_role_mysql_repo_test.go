package repo

import (
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// roleSQLState 执行生产仓储生成的SQL并模拟事务提交/回滚；不替代真实MySQL锁验收。
type roleSQLState struct {
	mu                                              sync.Mutex
	ownerID                                         uint64
	ownerEnabled, targetDeleted, created, failAudit bool
	role, status                                    int
	version                                         uint64
	password                                        string
	audits, commits, rollbacks                      int
	statements                                      []string
}
type roleSQLConnector struct{ state *roleSQLState }
type roleSQLDriver struct{}
type roleSQLConn struct {
	state *roleSQLState
	tx    *roleSQLTx
}
type roleSQLTx struct {
	conn         *roleSQLConn
	stage        int
	role, status int
	version      uint64
	password     string
	created      bool
	audits       int
}

func (c *roleSQLConnector) Connect(context.Context) (driver.Conn, error) {
	return &roleSQLConn{state: c.state}, nil
}
func (*roleSQLConnector) Driver() driver.Driver        { return roleSQLDriver{} }
func (roleSQLDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }
func (*roleSQLConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (*roleSQLConn) Close() error { return nil }
func (c *roleSQLConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *roleSQLConn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.state.mu.Lock()
	c.tx = &roleSQLTx{conn: c, role: c.state.role, status: c.state.status, version: c.state.version, password: c.state.password, created: c.state.created, audits: c.state.audits}
	return c.tx, nil
}
func (tx *roleSQLTx) Commit() error {
	s := tx.conn.state
	s.role, s.status, s.version, s.password, s.created, s.audits = tx.role, tx.status, tx.version, tx.password, tx.created, tx.audits
	s.commits++
	tx.conn.tx = nil
	s.mu.Unlock()
	return nil
}
func (tx *roleSQLTx) Rollback() error {
	tx.conn.state.rollbacks++
	tx.conn.tx = nil
	tx.conn.state.mu.Unlock()
	return nil
}

type roleSQLRows struct {
	columns []string
	row     []driver.Value
	read    bool
}

func (r *roleSQLRows) Columns() []string { return r.columns }
func (*roleSQLRows) Close() error        { return nil }
func (r *roleSQLRows) Next(values []driver.Value) error {
	if r.read || r.row == nil {
		return io.EOF
	}
	r.read = true
	copy(values, r.row)
	return nil
}
func roleInt(value driver.NamedValue) int64 {
	switch n := value.Value.(type) {
	case int64:
		return n
	case uint64:
		return int64(n)
	default:
		panic(fmt.Sprintf("unexpected integer %T", value.Value))
	}
}

func (c *roleSQLConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.state.statements = append(c.state.statements, query)
	if c.tx == nil {
		return nil, fmt.Errorf("query outside transaction: %s", query)
	}
	switch {
	case strings.Contains(query, "FROM `system_ownership`"):
		if c.tx.stage != 0 || !strings.Contains(query, "id = ? AND owner_admin_id = ?") || !strings.Contains(query, "FOR UPDATE") || len(args) != 3 || roleInt(args[0]) != 1 {
			return nil, fmt.Errorf("ownership lock missing: %s %v", query, args)
		}
		rows := &roleSQLRows{columns: []string{"id", "owner_admin_id"}}
		if uint64(roleInt(args[1])) == c.state.ownerID {
			rows.row = []driver.Value{int64(1), int64(c.state.ownerID)}
			c.tx.stage = 1
		}
		return rows, nil
	case strings.Contains(query, "FROM `admin`"):
		if c.tx.stage != 1 || !strings.Contains(query, "id = ? AND role = ? AND status = ?") || !strings.Contains(query, "`admin`.`deleted_at` IS NULL") || !strings.Contains(query, "FOR UPDATE") || len(args) != 4 || roleInt(args[1]) != 0 || roleInt(args[2]) != 1 {
			return nil, fmt.Errorf("owner identity lock missing: %s %v", query, args)
		}
		rows := &roleSQLRows{columns: []string{"id", "role", "status"}}
		if c.state.ownerEnabled && uint64(roleInt(args[0])) == c.state.ownerID {
			rows.row = []driver.Value{int64(c.state.ownerID), int64(0), int64(1)}
			c.tx.stage = 2
		}
		return rows, nil
	default:
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
}

type roleSQLResult struct {
	id   int64
	rows int64
}

func (r roleSQLResult) LastInsertId() (int64, error) { return r.id, nil }
func (r roleSQLResult) RowsAffected() (int64, error) { return r.rows, nil }
func roleInsertValues(query string, args []driver.NamedValue) map[string]driver.NamedValue {
	_, rest, _ := strings.Cut(query, "(")
	cols, _, _ := strings.Cut(rest, ")")
	result := map[string]driver.NamedValue{}
	for i, col := range strings.Split(cols, ",") {
		if i < len(args) {
			result[strings.Trim(col, " `")] = args[i]
		}
	}
	return result
}
func (c *roleSQLConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.state.statements = append(c.state.statements, query)
	if c.tx == nil || c.tx.stage != 2 {
		return nil, fmt.Errorf("write without owner locks: %s", query)
	}
	switch {
	case strings.HasPrefix(query, "UPDATE `admin`"):
		set, where, ok := strings.Cut(query, " WHERE ")
		if !ok || !strings.Contains(where, "id = ? AND role = ? AND status = ? AND token_version = ?") || !strings.Contains(where, "`admin`.`deleted_at` IS NULL") || !strings.Contains(set, "token_version + ?") {
			return nil, fmt.Errorf("conditional write guard missing: %s", query)
		}
		n := len(args)
		if n < 5 || roleInt(args[n-4]) != 2 || int(roleInt(args[n-3])) != c.tx.role || int(roleInt(args[n-2])) != c.tx.status || uint64(roleInt(args[n-1])) != c.tx.version || c.state.targetDeleted {
			return roleSQLResult{rows: 0}, nil
		}
		_, assignments, _ := strings.Cut(set, " SET ")
		for i, assignment := range strings.Split(assignments, ",") {
			column, _, _ := strings.Cut(assignment, "=")
			switch strings.Trim(column, " `") {
			case "role":
				c.tx.role = int(roleInt(args[i]))
			case "status":
				c.tx.status = int(roleInt(args[i]))
			case "password":
				c.tx.password = args[i].Value.(string)
			case "token_version":
				c.tx.version += uint64(roleInt(args[i]))
			case "update_at":
			default:
				return nil, fmt.Errorf("unowned update column: %s", column)
			}
		}
		return roleSQLResult{rows: 1}, nil
	case strings.HasPrefix(query, "INSERT INTO `admin`"):
		values := roleInsertValues(query, args)
		if !do.AdminRoleAssignable(int(roleInt(values["role"]))) || roleInt(values["status"]) != 1 {
			return nil, errors.New("invalid created role/status")
		}
		c.tx.role = int(roleInt(values["role"]))
		c.tx.status = 1
		c.tx.version = uint64(roleInt(values["token_version"]))
		c.tx.created = true
		return roleSQLResult{id: 2, rows: 1}, nil
	case strings.HasPrefix(query, "INSERT INTO `admin_role_audit`"):
		if strings.Contains(query, "password") || strings.Contains(query, "token_version") {
			return nil, errors.New("private field in audit")
		}
		values := roleInsertValues(query, args)
		if roleInt(values["operator_id"]) != 1 || roleInt(values["target_id"]) != 2 {
			return nil, errors.New("audit identities lost")
		}
		if int(roleInt(values["after_role"])) != c.tx.role || int(roleInt(values["after_status"])) != c.tx.status {
			return nil, errors.New("audit after snapshot mismatch")
		}
		if values["action"].Value == "admin.create" {
			if roleInt(values["before_role"]) != -1 || roleInt(values["before_status"]) != -1 {
				return nil, errors.New("creation audit requires absent before snapshot")
			}
		} else if int(roleInt(values["before_role"])) != c.state.role || int(roleInt(values["before_status"])) != c.state.status {
			return nil, errors.New("audit before snapshot mismatch")
		}
		if c.state.failAudit {
			return nil, errors.New("audit unavailable")
		}
		c.tx.audits++
		return roleSQLResult{id: int64(c.tx.audits), rows: 1}, nil
	default:
		return nil, fmt.Errorf("unexpected write: %s", query)
	}
}

func newRoleSQLRepo(t *testing.T) (domainrepo.AdminRoleRepo, *roleSQLState) {
	t.Helper()
	state := &roleSQLState{ownerID: 1, ownerEnabled: true, role: 1, status: 1, version: 7, password: "old-hash"}
	pool := sql.OpenDB(&roleSQLConnector{state: state})
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = pool.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return NewAdminRoleMysqlRepo(db), state
}

func TestAdminRoleTransactionCommitsAuditAndRevokesToken(t *testing.T) {
	r, state := newRoleSQLRepo(t)
	role := 1
	err := r.ApplyAdminChange(context.Background(), &do.AdminManagementChange{OperatorID: 1, TargetID: 2, ExpectedRole: 1, ExpectedStatus: 1, ExpectedTokenVersion: 7, Role: &role, Action: "admin.role"})
	if err != nil || state.role != 1 || state.version != 8 || state.audits != 1 || state.commits != 1 || state.rollbacks != 0 {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}
func TestAdminAuditFailureRollsBackAccountAndToken(t *testing.T) {
	for _, action := range []string{"admin.role", "admin.status", "admin.password"} {
		t.Run(action, func(t *testing.T) {
			r, state := newRoleSQLRepo(t)
			state.failAudit = true
			change := &do.AdminManagementChange{OperatorID: 1, TargetID: 2, ExpectedRole: 1, ExpectedStatus: 1, ExpectedTokenVersion: 7, Action: action}
			role, status, hash := 1, 0, "new-hash"
			switch action {
			case "admin.role":
				change.Role = &role
			case "admin.status":
				change.Status = &status
			case "admin.password":
				change.PasswordHash = &hash
			}
			err := r.ApplyAdminChange(context.Background(), change)
			if err == nil || state.role != 1 || state.status != 1 || state.version != 7 || state.password != "old-hash" || state.audits != 0 || state.commits != 0 || state.rollbacks != 1 {
				t.Fatalf("state=%+v err=%v", state, err)
			}
		})
	}
}
func TestAdminConditionalRoleTransactionRejectsChangedOrDeletedTarget(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		r, state := newRoleSQLRepo(t)
		state.targetDeleted = deleted
		role := 1
		expected := uint64(6)
		if deleted {
			expected = 7
		}
		err := r.ApplyAdminChange(context.Background(), &do.AdminManagementChange{OperatorID: 1, TargetID: 2, ExpectedRole: 1, ExpectedStatus: 1, ExpectedTokenVersion: expected, Role: &role, Action: "admin.role"})
		if !errors.Is(err, domainrepo.ErrNoRowsAffected) || state.role != 1 || state.version != 7 || state.audits != 0 || state.rollbacks != 1 {
			t.Fatalf("state=%+v err=%v", state, err)
		}
	}
}
func TestAdminTransactionRechecksOwnerInsideLocks(t *testing.T) {
	for _, changeOwner := range []bool{false, true} {
		r, state := newRoleSQLRepo(t)
		if changeOwner {
			state.ownerID = 9
		} else {
			state.ownerEnabled = false
		}
		role := 1
		err := r.ApplyAdminChange(context.Background(), &do.AdminManagementChange{OperatorID: 1, TargetID: 2, ExpectedRole: 1, ExpectedStatus: 1, ExpectedTokenVersion: 7, Role: &role, Action: "admin.role"})
		if err == nil || state.version != 7 || state.audits != 0 || state.commits != 0 || state.rollbacks != 1 {
			t.Fatalf("state=%+v err=%v", state, err)
		}
	}
}
func TestManagedAdminCreateAuditFailureRollsBackIdentity(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r, state := newRoleSQLRepo(t)
		state.failAudit = fail
		admin := &do.AdminDO{AdminName: "ordinary", Password: "hash", Role: 1, Status: 1, CreateAt: time.Now(), UpdateAt: time.Now()}
		err := r.CreateManagedAdmin(context.Background(), 1, admin)
		if fail {
			if err == nil || state.created || admin.ID != 0 || state.audits != 0 || state.rollbacks != 1 {
				t.Fatalf("rollback state=%+v admin=%+v err=%v", state, admin, err)
			}
		} else if err != nil || !state.created || admin.ID != 2 || state.audits != 1 || state.commits != 1 {
			t.Fatalf("commit state=%+v admin=%+v err=%v", state, admin, err)
		}
	}
}
func TestAdminTransactionRejectsUnassignableAndSelfChanges(t *testing.T) {
	for _, role := range []int{0, 2, 3, 4, -1} {
		r, state := newRoleSQLRepo(t)
		err := r.ApplyAdminChange(context.Background(), &do.AdminManagementChange{OperatorID: 1, TargetID: 2, ExpectedRole: 1, ExpectedStatus: 1, Role: &role, Action: "admin.role"})
		if !errors.Is(err, gorm.ErrInvalidData) || len(state.statements) != 0 {
			t.Fatalf("role=%d state=%+v err=%v", role, state, err)
		}
	}
	r, state := newRoleSQLRepo(t)
	role := 1
	err := r.ApplyAdminChange(context.Background(), &do.AdminManagementChange{OperatorID: 1, TargetID: 1, ExpectedRole: 1, ExpectedStatus: 1, Role: &role, Action: "admin.role"})
	if !errors.Is(err, gorm.ErrInvalidData) || len(state.statements) != 0 {
		t.Fatalf("self state=%+v err=%v", state, err)
	}
}
