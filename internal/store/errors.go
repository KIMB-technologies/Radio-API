package store

import (
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Sentinel errors of the store. The API maps them to HTTP status codes with errors.Is.
var (
	// ErrNotFound means the requested row does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the change clashes with unique data (username, MAC, R-ID, claimed radio).
	ErrConflict = errors.New("conflict")
	// ErrInvalid means the input is wrong. Errors wrapping it keep their own chain, e.g. for http.MaxBytesError.
	ErrInvalid = errors.New("invalid input")
)

// invalidInput marks an error as caused by the input and keeps the wrapped error reachable.
type invalidInput struct {
	err error
}

func (e invalidInput) Error() string { return e.err.Error() }

func (e invalidInput) Unwrap() error { return e.err }

// Is reports whether target is ErrInvalid.
func (e invalidInput) Is(target error) bool { return target == ErrInvalid }

// invalidf returns an error that matches ErrInvalid.
func invalidf(format string, args ...any) error {
	return invalidInput{fmt.Errorf(format, args...)}
}

// sqliteCode returns the extended result code of a SQLite error, or 0 for other errors.
func sqliteCode(err error) int {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return 0
}

// isUnique reports whether err is a UNIQUE or PRIMARY KEY constraint violation of SQLite.
func isUnique(err error) bool {
	code := sqliteCode(err)
	return code == sqlite3.SQLITE_CONSTRAINT_UNIQUE || code == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}

// isForeignKey reports whether err is a foreign key violation of SQLite.
func isForeignKey(err error) bool {
	return sqliteCode(err) == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}
