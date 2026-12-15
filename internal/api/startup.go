package api

import (
	"context"
	"errors"

	"github.com/KIMB-technologies/Radio-API/internal/auth"
	"github.com/KIMB-technologies/Radio-API/internal/store"
)

// EnsureInitialAdmin makes sure an admin with the given credentials exists.
// A missing user is created. An existing user gets admin rights and the password is reset, which revokes its tokens.
// Without both values, the database must already contain a user.
func EnsureInitialAdmin(ctx context.Context, st *store.Store, username, password string) error {
	if username == "" && password == "" {
		n, err := st.CountUsers(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("ADMIN_USER and ADMIN_PW are required: the database has no user yet")
		}
		return nil
	}
	if username == "" || password == "" {
		return errors.New("ADMIN_USER and ADMIN_PW must be set together")
	}
	if err := checkUsername(username); err != nil {
		return errors.New("ADMIN_USER: " + err.Error())
	}
	if err := checkPassword(password); err != nil {
		return errors.New("ADMIN_PW: " + err.Error())
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	existing, err := st.GetUserByName(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		_, err = st.CreateUser(ctx, username, hash, true)
		return err
	}
	if err != nil {
		return err
	}
	_, err = st.UpdateUser(ctx, existing.ID, username, true, &hash)
	return err
}
