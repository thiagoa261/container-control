package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrTokenExists = errors.New("já existe um token com este nome")

// Token dá acesso ao painel por MCP.
type Token struct {
	ID         int64
	Username   string
	Name       string
	FullAccess bool
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

const tokenColumns = `t.id, u.username, t.name, t.full_access, t.created_at, t.last_used_at`

func (s *Store) AddToken(ctx context.Context, userID int64, name, hash string, fullAccess bool, now time.Time) error {
	added, err := s.changed(ctx, `
		INSERT INTO tokens (user_id, name, token_hash, full_access, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, name) DO NOTHING`,
		userID, name, hash, fullAccess, now.Unix())

	if err == nil && !added {
		return ErrTokenExists
	}

	return err
}

func (s *Store) Tokens(ctx context.Context, userID int64) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+tokenColumns+`
		FROM tokens t JOIN users u ON u.id = t.user_id
		WHERE t.user_id = ?
		ORDER BY t.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Token
	for rows.Next() {
		token, err := scanToken(rows)
		if err != nil {
			return nil, err
		}

		list = append(list, token)
	}

	return list, rows.Err()
}

func (s *Store) Token(ctx context.Context, userID, id int64) (Token, error) {
	return scanToken(s.db.QueryRowContext(ctx, `
		SELECT `+tokenColumns+`
		FROM tokens t JOIN users u ON u.id = t.user_id
		WHERE t.user_id = ? AND t.id = ?`, userID, id))
}

func (s *Store) TokenByHash(ctx context.Context, hash string) (Token, error) {
	return scanToken(s.db.QueryRowContext(ctx, `
		SELECT `+tokenColumns+`
		FROM tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ?`, hash))
}

func (s *Store) TouchToken(ctx context.Context, id int64, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tokens SET last_used_at = ? WHERE id = ?`, now.Unix(), id)

	return err
}

func (s *Store) DeleteToken(ctx context.Context, userID, id int64) error {
	deleted, err := s.changed(ctx, `DELETE FROM tokens WHERE user_id = ? AND id = ?`, userID, id)
	if err == nil && !deleted {
		return ErrNotFound
	}

	return err
}

func scanToken(row interface{ Scan(...any) error }) (Token, error) {
	var token Token
	var createdAt int64
	var lastUsedAt sql.NullInt64

	err := row.Scan(&token.ID, &token.Username, &token.Name, &token.FullAccess, &createdAt, &lastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}

	if err != nil {
		return Token{}, err
	}

	token.CreatedAt = time.Unix(createdAt, 0)

	if lastUsedAt.Valid {
		at := time.Unix(lastUsedAt.Int64, 0)
		token.LastUsedAt = &at
	}

	return token, nil
}
