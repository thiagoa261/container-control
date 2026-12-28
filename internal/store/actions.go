package store

import (
	"context"
	"time"
)

type Action struct {
	ID            int64
	ContainerName string
	Action        string
	Origin        string
	Username      string
	// TokenName identifica o token quando a ação veio por MCP.
	TokenName string
	OK        bool
	Detail    string
	CreatedAt time.Time
}

// AddAction registra com a hora atual quando CreatedAt está vazio.
func (s *Store) AddAction(ctx context.Context, a Action) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO actions (container_name, action, origin, username, token_name, ok, detail, created_at)
		VALUES (?, ?, ?, nullif(?, ''), ?, ?, ?, ?)`,
		a.ContainerName, a.Action, a.Origin, a.Username, a.TokenName, a.OK, a.Detail, a.CreatedAt.Unix())

	return err
}

// Actions devolve as ações da mais nova para a mais antiga.
// container vazio traz todos; before igual a zero começa da mais recente.
func (s *Store) Actions(ctx context.Context, container string, before int64, limit int) ([]Action, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, container_name, action, origin, coalesce(username, ''), token_name, ok, detail, created_at
		FROM actions
		WHERE (?1 = '' OR container_name = ?1) AND (?2 = 0 OR id < ?2)
		ORDER BY id DESC
		LIMIT ?3`, container, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var actions []Action
	for rows.Next() {
		var a Action
		var createdAt int64

		if err := rows.Scan(&a.ID, &a.ContainerName, &a.Action, &a.Origin, &a.Username, &a.TokenName, &a.OK, &a.Detail, &createdAt); err != nil {
			return nil, err
		}

		a.CreatedAt = time.Unix(createdAt, 0)
		actions = append(actions, a)
	}

	return actions, rows.Err()
}

func (s *Store) ActionContainers(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT container_name FROM actions ORDER BY container_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}

		names = append(names, name)
	}

	return names, rows.Err()
}

func (s *Store) DeleteActionsBefore(ctx context.Context, limit time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM actions WHERE created_at < ?`, limit.Unix())

	return err
}
