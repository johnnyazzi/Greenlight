// Package db wraps database/sql so the rest of Greenlight can write one set of
// queries that run on both PostgreSQL and Microsoft SQL Server.
//
// Conventions for portable SQL in this codebase:
//   - Write placeholders as "?"; they are rewritten to $1.. (Postgres) or @p1.. (SQL Server).
//   - Paginate with "OFFSET n ROWS FETCH NEXT m ROWS ONLY" (supported by both).
//   - Use InsertID instead of RETURNING / OUTPUT.
//   - Pass booleans and timestamps as parameters rather than literals.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
)

type Dialect string

const (
	Postgres  Dialect = "postgres"
	SQLServer Dialect = "sqlserver"
)

// Querier is satisfied by both *sql.DB and *sql.Tx.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Conn runs portable queries against a database or a transaction.
type Conn struct {
	q       Querier
	Dialect Dialect
}

type DB struct {
	Conn
	SQL *sql.DB
}

func Open(driver, url string) (*DB, error) {
	d := Dialect(driver)
	driverName := "pgx"
	if d == SQLServer {
		driverName = "sqlserver"
	}
	sqldb, err := sql.Open(driverName, url)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(25)
	sqldb.SetMaxIdleConns(10)
	sqldb.SetConnMaxLifetime(30 * time.Minute)

	var pingErr error
	for i := 0; i < 30; i++ { // databases in containers can take a while to come up
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		pingErr = sqldb.PingContext(ctx)
		cancel()
		if pingErr == nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if pingErr != nil {
		sqldb.Close()
		return nil, fmt.Errorf("connect to %s: %w", driver, pingErr)
	}
	return &DB{Conn: Conn{q: sqldb, Dialect: d}, SQL: sqldb}, nil
}

func (d *DB) Close() error { return d.SQL.Close() }

// Tx runs fn inside a transaction, committing if it returns nil.
func (d *DB) Tx(ctx context.Context, fn func(c Conn) error) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(Conn{q: tx, Dialect: d.Dialect}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Rebind converts "?" placeholders into the dialect's positional form.
func (c Conn) Rebind(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 16)
	n := 0
	for i := 0; i < len(query); i++ {
		if query[i] != '?' {
			b.WriteByte(query[i])
			continue
		}
		n++
		if c.Dialect == SQLServer {
			b.WriteString("@p")
		} else {
			b.WriteByte('$')
		}
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}

func (c Conn) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return c.q.ExecContext(ctx, c.Rebind(query), args...)
}

func (c Conn) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return c.q.QueryContext(ctx, c.Rebind(query), args...)
}

func (c Conn) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return c.q.QueryRowContext(ctx, c.Rebind(query), args...)
}

// InsertID inserts a row and returns its generated id column.
func (c Conn) InsertID(ctx context.Context, table string, cols []string, args ...any) (int64, error) {
	if len(cols) != len(args) {
		return 0, fmt.Errorf("InsertID: %d columns but %d values", len(cols), len(args))
	}
	ph := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	colList := strings.Join(cols, ", ")
	var q string
	if c.Dialect == SQLServer {
		q = fmt.Sprintf("INSERT INTO %s (%s) OUTPUT INSERTED.id VALUES (%s)", table, colList, ph)
	} else {
		q = fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING id", table, colList, ph)
	}
	var id int64
	err := c.QueryRow(ctx, q, args...).Scan(&id)
	return id, err
}

// In expands a list into "(?, ?, ?)" with matching args, for IN clauses.
func In[T any](vals []T) (string, []any) {
	if len(vals) == 0 {
		return "(NULL)", nil
	}
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?, ", len(vals)), ", ") + ")", args
}

// MaxInList is the most values to put in one IN list. SQL Server allows at most
// 2100 parameters per statement, so long lists must be split with Chunks.
const MaxInList = 1000

// Chunks splits vals into slices of at most size elements.
func Chunks[T any](vals []T, size int) [][]T {
	var out [][]T
	for len(vals) > size {
		out = append(out, vals[:size])
		vals = vals[size:]
	}
	if len(vals) > 0 {
		out = append(out, vals)
	}
	return out
}

// IsUniqueViolation reports whether err is a unique-constraint failure on either database.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "SQLSTATE 23505") || // postgres
		strings.Contains(s, "duplicate key") || // both
		strings.Contains(s, "Violation of UNIQUE KEY") // sql server
}

var ErrNotFound = errors.New("not found")

//go:embed migrations
var migrationsFS embed.FS

// Migrate applies any migrations for this dialect that have not run yet.
func (d *DB) Migrate(ctx context.Context) error {
	create := `CREATE TABLE schema_migrations (version VARCHAR(255) NOT NULL PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL)`
	exists := `SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'schema_migrations'`
	if d.Dialect == SQLServer {
		create = `CREATE TABLE schema_migrations (version NVARCHAR(255) NOT NULL PRIMARY KEY, applied_at DATETIME2 NOT NULL)`
	}
	var n int
	if err := d.QueryRow(ctx, exists).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := d.Exec(ctx, create); err != nil {
			return fmt.Errorf("create schema_migrations: %w", err)
		}
	}

	dir := "migrations/" + string(d.Dialect)
	entries, err := fs.ReadDir(migrationsFS, dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var done int
		if err := d.QueryRow(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, name).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile(dir + "/" + name)
		if err != nil {
			return err
		}
		err = d.Tx(ctx, func(c Conn) error {
			for _, stmt := range splitStatements(string(body)) {
				if _, err := c.q.ExecContext(ctx, stmt); err != nil {
					return fmt.Errorf("%s: %w\n%s", name, err, stmt)
				}
			}
			_, err := c.Exec(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name, time.Now().UTC())
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// splitStatements splits a migration on semicolons that end a line.
// Migration files must not contain semicolons inside string literals.
func splitStatements(body string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "--") || trimmed == "" {
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
		if strings.HasSuffix(trimmed, ";") {
			s := strings.TrimSuffix(strings.TrimSpace(cur.String()), ";")
			out = append(out, s)
			cur.Reset()
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}
