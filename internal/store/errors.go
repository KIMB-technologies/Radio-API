package store

import (
	"errors"
	"fmt"
	"strings"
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

// isUnique reports whether err is a UNIQUE constraint violation of SQLite.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// isForeignKey reports whether err is a foreign key violation of SQLite.
func isForeignKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}
