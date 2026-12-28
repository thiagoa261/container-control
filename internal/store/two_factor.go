package store

import (
	"context"
	"database/sql"
)

// EnableTwoFactor liga o dois fatores e encerra as outras sessões do usuário.
// step é o período do código usado para ligar, que não pode valer de novo.
func (s *Store) EnableTwoFactor(
	ctx context.Context,
	userID int64,
	secret string,
	step int64,
	recoveryHashes []string,
	currentSession string,
) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `UPDATE users SET totp_secret = ?, totp_last_step = ? WHERE id = ?`, secret, step, userID)
	if err != nil {
		return err
	}

	if err := deleteRecoveryCodes(ctx, tx, userID); err != nil {
		return err
	}

	for _, hash := range recoveryHashes {
		_, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, userID, hash)
		if err != nil {
			return err
		}
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, currentSession)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// DisableTwoFactor também revoga os tokens, que só existem para quem usa o dois fatores.
func (s *Store) DisableTwoFactor(ctx context.Context, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `UPDATE users SET totp_secret = '', totp_last_step = 0 WHERE id = ?`, userID)
	if err != nil {
		return err
	}

	if err := deleteRecoveryCodes(ctx, tx, userID); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE user_id = ?`, userID); err != nil {
		return err
	}

	return tx.Commit()
}

// UseTOTPStep gasta um período. Devolve falso se ele, ou um mais novo, já foi usado.
func (s *Store) UseTOTPStep(ctx context.Context, userID, step int64) (bool, error) {
	return s.changed(ctx, `
		UPDATE users SET totp_last_step = ?1
		WHERE id = ?2 AND totp_secret <> '' AND totp_last_step < ?1`, step, userID)
}

// UseRecoveryCode gasta um código de recuperação. Devolve falso se ele não existe.
func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, hash string) (bool, error) {
	return s.changed(ctx, `DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?`, userID, hash)
}

func (s *Store) RecoveryCodesLeft(ctx context.Context, userID int64) (int, error) {
	var left int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id = ?`, userID).Scan(&left)

	return left, err
}

func (s *Store) changed(ctx context.Context, query string, args ...any) (bool, error) {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}

	count, err := result.RowsAffected()

	return count > 0, err
}

func deleteRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID)

	return err
}
