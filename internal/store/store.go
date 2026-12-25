// Package store keeps users, radios, stations, podcasts and the radio state
// (UnRead, last stations) in a SQLite database and handles JSON dumps.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" driver (pure Go, no cgo)
)

// Store is the SQLite database of the app.
type Store struct {
	db *sql.DB
}

// uriPath escapes the characters of a file name that have a meaning in the SQLite URI: without it, a name such as
// "my#radios.db" opens another file, and a "?" also drops the pragmas.
var uriPath = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

// Open opens the database at path (created if missing) and applies pending migrations.
func Open(path string) (*Store, error) {
	// SQLite would create the file readable for every user of the machine, but it holds password hashes and private
	// links. SQLite takes an empty file as a new database, and gives its journal the same permissions.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		err = file.Close()
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create database: %w", err)
	}
	dsn := "file:" + uriPath.Replace(path) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// A single connection serializes access and keeps the pragmas on every use.
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(context.Background(), currentSchema); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Ping runs a query on the database, so it reports an unusable database (closed, locked too long, broken file).
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// migrate applies the migrations newer than the version stored in the database, up to the schema version target.
func (s *Store) migrate(ctx context.Context, target int) (err error) {
	// one connection for all of it, since the foreign keys are a setting of the connection
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer conn.Close()

	var current int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > target {
		return fmt.Errorf("database schema version %d is newer than supported version %d", current, target)
	}
	if current == target {
		return nil
	}
	// SQLite ignores this setting inside a transaction, so it cannot be a part of the migrations
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("turn foreign keys off: %w", err)
	}
	defer func() {
		if _, onErr := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err == nil && onErr != nil {
			err = fmt.Errorf("turn foreign keys on: %w", onErr)
		}
	}()
	for v := current; v < target; v++ {
		if err := apply(ctx, conn, v+1, migrations[v]); err != nil {
			return err
		}
	}
	return nil
}

// apply runs one migration and sets the schema version in the same transaction.
func apply(ctx context.Context, conn *sql.Conn, version int, script string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migration %d: %w", version, err)
	}
	defer tx.Rollback()

	// with foreign keys on, a migration that replaces a table would delete data
	var foreignKeys bool
	if err := tx.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil || foreignKeys {
		return fmt.Errorf("migration %d: foreign keys are on (%v)", version, err)
	}
	if _, err := tx.ExecContext(ctx, script); err != nil {
		return fmt.Errorf("migration %d: %w", version, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("migration %d: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migration %d: %w", version, err)
	}
	return nil
}
