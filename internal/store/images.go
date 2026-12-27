package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (s *Store) SaveImageDefaults(ctx context.Context, imageID string, config []byte) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO image_defaults (image_id, config) VALUES (?, ?)
		ON CONFLICT (image_id) DO NOTHING`, imageID, config)

	return err
}

func (s *Store) ImageDefaults(ctx context.Context, imageID string) ([]byte, error) {
	var config []byte

	err := s.db.QueryRowContext(ctx, `SELECT config FROM image_defaults WHERE image_id = ?`, imageID).Scan(&config)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}

	return config, err
}

// KeepImageDefaults apaga os registros das imagens que não estão na lista.
func (s *Store) KeepImageDefaults(ctx context.Context, imageIDs []string) error {
	list, err := json.Marshal(imageIDs)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		DELETE FROM image_defaults
		WHERE image_id NOT IN (SELECT value FROM json_each(?))`, string(list))

	return err
}
