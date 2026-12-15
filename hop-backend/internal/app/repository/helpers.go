package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// ErrNotFound is returned by Get* methods when no row matches the query.
// Callers should errors.Is against this rather than against sql.ErrNoRows.
var ErrNotFound = errors.New("repository: not found")

// parseMySQLTime accepts the two layouts the MySQL driver hands us when
// `parseTime=true` is NOT set on the DSN (the default for this project).
// The strings carry no zone and time.Parse labels them UTC — which is
// correct, because the DSN pins the session time_zone to UTC
// (config.GetDSN): every timestamp in this system IS UTC.
func parseMySQLTime(s string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05.000000", s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("unparseable mysql timestamp %q", s)
}

// parseMySQLTimeNullable handles a *string column that may be NULL.
func parseMySQLTimeNullable(s sql.NullString) (*time.Time, error) {
	if !s.Valid {
		return nil, nil
	}
	t, err := parseMySQLTime(s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// isDuplicate reports a MySQL duplicate key error (1062), on the named key
// when key is not empty.
func isDuplicate(err error, key string) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062 && (key == "" || strings.Contains(me.Message, key))
}

// isDeadlock reports a MySQL deadlock (1213): the transaction was rolled
// back and may be tried again.
func isDeadlock(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1213
}

// retry runs a transaction up to three times in all while MySQL reports a
// deadlock.
func retry(f func() error) error {
	err := f()
	for try := 2; try <= 3 && isDeadlock(err); try++ {
		err = f()
	}
	return err
}

// inTx runs f in one transaction and commits when f returns nil.
func inTx(conn *sql.DB, where string, f func(ctx context.Context, tx *sql.Tx) error) error {
	return retry(func() error {
		ctx := context.Background()
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("%s: begin: %w", where, err)
		}
		defer tx.Rollback()
		if err := f(ctx, tx); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("%s: commit: %w", where, err)
		}
		return nil
	})
}

// placeholders is "?, ?, ?" for n values.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// anys turns strings into query arguments.
func anys[T any](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// fromUnix is a moment read with UNIX_TIMESTAMP(col), in UTC.
func fromUnix(n int64) time.Time { return time.Unix(n, 0).UTC() }

// nullableString is a NULL-able column as a *string.
func nullableString(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	return &ns.String
}
