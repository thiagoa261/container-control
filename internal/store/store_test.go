package store

import (
	"path/filepath"
	"testing"
)

func TestOpenAppliesMigrationsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dados", "painel.db")

	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := first.db.Exec(`INSERT INTO users (username, password_hash, created_at) VALUES ('ana', 'x', 0)`); err != nil {
		t.Fatal(err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer second.Close()

	var users, version int
	if err := second.db.QueryRow(`SELECT count(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}

	if err := second.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}

	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}

	if users != 1 || version != len(files) {
		t.Errorf("usuários = %d, versão = %d", users, version)
	}
}

func TestOpenEnforcesForeignKeys(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "painel.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer s.Close()
	if _, err := s.db.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ('h', 99, 0)`); err == nil {
		t.Error("sessão de usuário inexistente deveria falhar")
	}
}
