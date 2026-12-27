package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/thiagoa261/container-control/internal/store"
)

func TestSyncAdmin(t *testing.T) {
	ctx := context.Background()

	db, err := store.Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sync := func(username, password string) {
		t.Helper()

		if err := SyncAdmin(ctx, db, username, password); err != nil {
			t.Fatal(err)
		}
	}

	sync("thiago", "primeira senha")
	user, err := db.UserByName(ctx, "thiago")
	if err != nil || !VerifyPassword(user.PasswordHash, "primeira senha") {
		t.Fatalf("usuário não foi criado: %v", err)
	}

	sessions := NewSessions(db)
	token, err := sessions.Create(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	sync("thiago", "primeira senha")
	if _, err := sessions.User(ctx, token); err != nil {
		t.Error("reiniciar com a mesma senha não deveria encerrar a sessão")
	}

	sync("thiago", "segunda senha")
	if _, err := sessions.User(ctx, token); err == nil {
		t.Error("trocar a senha deveria encerrar a sessão")
	}

	sync("admin", "segunda senha")
	if _, err := db.UserByName(ctx, "thiago"); !errors.Is(err, store.ErrNotFound) {
		t.Error("o usuário antigo ainda consegue entrar")
	}
}
