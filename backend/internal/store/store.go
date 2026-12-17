// Package store is the SQLite implementation of the domain packages' Store
// interfaces. Plain database/sql with hand-written SQL; no ORM (ADR-0001).
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"oblak/internal/secret"
)

//go:embed schema.sql
var schema string

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
	// secrets encrypts agent tokens; nil stores them as plain text, which
	// only tests do (ADR-0009).
	secrets *secret.Box
}

// Option configures Open.
type Option func(*Store)

// WithSecrets encrypts secrets such as agent tokens with box. Open also
// encrypts any that were stored as plain text before.
func WithSecrets(box *secret.Box) Option {
	return func(s *Store) { s.secrets = box }
}

// Open opens (or creates) the database file and applies the schema.
func Open(ctx context.Context, path string, opts ...Option) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection serializes writes: no "database is locked" surprises,
	// and plenty fast for a demo platform.
	db.SetMaxOpenConns(1)

	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	s := &Store{db: db}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.sealPlaintextSecrets(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("encrypt stored secrets: %w", err)
	}
	return s, nil
}

// columnsAdded lists columns added to a table after it first shipped.
// schema.sql's CREATE TABLE IF NOT EXISTS gives them to new databases; an
// existing table never runs that CREATE again, so migrate adds them there.
// Only append here, and only nullable columns or ones with a DEFAULT.
var columnsAdded = []struct{ table, column, definition string }{
	{"hosts", "agent_cert_sha256", "TEXT NOT NULL DEFAULT ''"},
	{"deployments", "host_id", "INTEGER REFERENCES hosts (id)"},
}

// migrate adds every column from columnsAdded that the database lacks. It's
// safe to run on every start.
func migrate(ctx context.Context, db *sql.DB) error {
	for _, c := range columnsAdded {
		var n int
		err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.column).Scan(&n)
		if err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		// Identifiers can't be bound as parameters; these come from the list above, never from input.
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, c.table, c.column, c.definition)); err != nil {
			return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
		}
	}
	return nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
