package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const userColumns = `id, username, password_hash, is_admin`

// scanUser reads one row selected with userColumns.
func scanUser(sc interface{ Scan(...any) error }) (User, error) {
	var u User
	err := sc.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.IsAdmin)
	return u, err
}

// userOne maps a single-row query result to a User, or ErrNotFound.
func userOne(row *sql.Row) (User, error) {
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// CountUsers returns the number of user accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// ListUsers returns all users ordered by id.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	return queryAll(ctx, s.db, `SELECT `+userColumns+` FROM users ORDER BY id`,
		func(r *sql.Rows) (User, error) { return scanUser(r) })
}

// GetUser returns the user with the given id, or ErrNotFound.
func (s *Store) GetUser(ctx context.Context, id int) (User, error) {
	return userOne(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

// GetUserByName returns the user with the given name, or ErrNotFound.
func (s *Store) GetUserByName(ctx context.Context, username string) (User, error) {
	return userOne(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username))
}

// CreateUser adds a user with an already hashed password. It returns ErrConflict if the name is taken.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, isAdmin bool) (User, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, is_admin) VALUES (?, ?, ?)`,
		username, passwordHash, isAdmin)
	if isUnique(err) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: int(id), Username: username, PasswordHash: passwordHash, IsAdmin: isAdmin}, nil
}

// UpdateUser sets name and admin flag. If passwordHash is not nil, the password is replaced
// and all login tokens of the user are revoked. It returns ErrNotFound or ErrConflict.
func (s *Store) UpdateUser(ctx context.Context, id int, username string, isAdmin bool, passwordHash *string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()

	var res sql.Result
	if passwordHash != nil {
		res, err = tx.ExecContext(ctx,
			`UPDATE users SET username = ?, is_admin = ?, password_hash = ? WHERE id = ?`,
			username, isAdmin, *passwordHash, id)
	} else {
		res, err = tx.ExecContext(ctx,
			`UPDATE users SET username = ?, is_admin = ? WHERE id = ?`,
			username, isAdmin, id)
	}
	if isUnique(err) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, err
	} else if n == 0 {
		return User{}, ErrNotFound
	}

	if passwordHash != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE user_id = ?`, id); err != nil {
			return User{}, err
		}
	}
	u, err := userOne(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

// ChangePassword sets the password hash of the user id and revokes all its tokens except keepTokenHash, the one
// of the session that changed it. It returns ErrNotFound if the user is missing.
func (s *Store) ChangePassword(ctx context.Context, id int, passwordHash, keepTokenHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM tokens WHERE user_id = ? AND token_hash <> ?`, id, keepTokenHash); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteUser removes a user together with its tokens and radios. It returns ErrNotFound if the user is missing.
func (s *Store) DeleteUser(ctx context.Context, id int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateToken stores the hash of a login token for userID.
func (s *Store) CreateToken(ctx context.Context, tokenHash string, userID int, createdAt, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO tokens (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, userID, createdAt.Unix(), expiresAt.Unix())
	return err
}

// UserByToken returns the user of a token hash that has not expired at now, or ErrNotFound.
func (s *Store) UserByToken(ctx context.Context, tokenHash string, now time.Time) (User, error) {
	return userOne(s.db.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.password_hash, u.is_admin
		 FROM tokens t JOIN users u ON u.id = t.user_id
		 WHERE t.token_hash = ? AND t.expires_at > ?`,
		tokenHash, now.Unix()))
}

// DeleteToken revokes one token hash. Unknown hashes are ignored.
func (s *Store) DeleteToken(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE token_hash = ?`, tokenHash)
	return err
}

// TokenInfo is a login token as it is listed for its user: when it was made and when it expires, never the token.
type TokenInfo struct {
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ListTokens returns the tokens of userID that have not expired at now, oldest first.
func (s *Store) ListTokens(ctx context.Context, userID int, now time.Time) ([]TokenInfo, error) {
	return queryAll(ctx, s.db,
		`SELECT created_at, expires_at FROM tokens WHERE user_id = ? AND expires_at > ? ORDER BY created_at, expires_at`,
		func(r *sql.Rows) (TokenInfo, error) {
			var created, expires int64
			err := r.Scan(&created, &expires)
			return TokenInfo{CreatedAt: time.Unix(created, 0).UTC(), ExpiresAt: time.Unix(expires, 0).UTC()}, err
		}, userID, now.Unix())
}

// DeleteExpiredTokens removes all tokens that expired at or before now.
func (s *Store) DeleteExpiredTokens(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE expires_at <= ?`, now.Unix())
	return err
}
