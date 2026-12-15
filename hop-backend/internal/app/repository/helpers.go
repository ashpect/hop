package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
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
