package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrNotFound = errors.New("registro não encontrado")

type User struct {
	ID           int64
	Username     string
	PasswordHash string

	// TOTPSecret é a chave do app autenticador, cifrada; vazia quando o dois fatores está desligado.
	TOTPSecret string
}

func (u User) TwoFactor() bool { return u.TOTPSecret != "" }

// SetUser cria o usuário ou troca a senha dele e encerra as sessões abertas.
func (s *Store) SetUser(ctx context.Context, username, passwordHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET password_hash = excluded.password_hash`,
		username, passwordHash, time.Now().Unix())
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username = ?)`, username)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) UserByName(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT id, username, password_hash, totp_secret FROM users WHERE username = ?`, username))
}

func (s *Store) User(ctx context.Context, id int64) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT id, username, password_hash, totp_secret FROM users WHERE id = ?`, id))
}

func (s *Store) DeleteUsersExcept(ctx context.Context, username string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE username <> ?`, username)

	return err
}

func scanUser(row *sql.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.TOTPSecret)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}

	return u, err
}
