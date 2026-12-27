package auth

import (
	"context"
	"errors"

	"github.com/thiagoa261/container-control/internal/store"
)

// SyncAdmin deixa no banco só o usuário informado. As sessões continuam
// abertas enquanto o nome e a senha forem os mesmos.
func SyncAdmin(ctx context.Context, db *store.Store, username, password string) error {
	user, err := db.UserByName(ctx, username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	if err != nil || !VerifyPassword(user.PasswordHash, password) {
		hash, err := HashPassword(password)
		if err != nil {
			return err
		}

		if err := db.SetUser(ctx, username, hash); err != nil {
			return err
		}
	}

	return db.DeleteUsersExcept(ctx, username)
}
