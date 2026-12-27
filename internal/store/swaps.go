package store

import (
	"context"
	"database/sql"
	"errors"
)

// Swap guarda como o container antigo estava antes de uma troca,
// para que ele volte igual se o painel cair no meio dela.
type Swap struct {
	ContainerID   string
	RestartPolicy string
	MaxRetries    int
	Running       bool
	Paused        bool
}

func (s *Store) SaveSwap(ctx context.Context, swap Swap) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO swaps (container_id, restart_policy, max_retries, running, paused)
		VALUES (?, ?, ?, ?, ?)`,
		swap.ContainerID, swap.RestartPolicy, swap.MaxRetries, swap.Running, swap.Paused)

	return err
}

func (s *Store) Swap(ctx context.Context, containerID string) (Swap, error) {
	swap := Swap{ContainerID: containerID}

	err := s.db.QueryRowContext(ctx, `
		SELECT restart_policy, max_retries, running, paused FROM swaps
		WHERE container_id = ?`, containerID).
		Scan(&swap.RestartPolicy, &swap.MaxRetries, &swap.Running, &swap.Paused)
	if errors.Is(err, sql.ErrNoRows) {
		return Swap{}, ErrNotFound
	}

	return swap, err
}

func (s *Store) DeleteSwap(ctx context.Context, containerID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM swaps WHERE container_id = ?`, containerID)

	return err
}
