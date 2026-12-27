package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Schedule struct {
	ID            int64
	ContainerName string
	Action        string

	// Days tem um bit por dia da semana; o bit 0 é domingo.
	Days uint8

	// Minutos a partir da meia-noite. Fim menor que o início passa para o dia seguinte.
	StartMinute int
	EndMinute   int
	Enabled     bool

	// LastWindowStart é o início da última janela já tratada.
	LastWindowStart *time.Time
	// Opened indica que a agenda parou o container, ou está parando, e deve religá-lo.
	Opened bool
}

const scheduleColumns = `id, container_name, action, days, start_minute, end_minute, enabled, last_window_start, opened`

func (s *Store) Schedules(ctx context.Context) ([]Schedule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+scheduleColumns+` FROM schedules
		ORDER BY container_name, start_minute, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Schedule
	for rows.Next() {
		schedule, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}

		list = append(list, schedule)
	}

	return list, rows.Err()
}

func (s *Store) Schedule(ctx context.Context, id int64) (Schedule, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+scheduleColumns+` FROM schedules WHERE id = ?`, id)

	schedule, err := scanSchedule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, ErrNotFound
	}

	return schedule, err
}

func (s *Store) AddSchedule(ctx context.Context, schedule Schedule) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO schedules (container_name, action, days, start_minute, end_minute, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		schedule.ContainerName, schedule.Action, schedule.Days,
		schedule.StartMinute, schedule.EndMinute, schedule.Enabled, time.Now().Unix())
	if err != nil {
		return 0, err
	}

	return result.LastInsertId()
}

// UpdateSchedule mantém o andamento da janela, a menos que o container tenha mudado.
func (s *Store) UpdateSchedule(ctx context.Context, schedule Schedule) error {
	return s.changeSchedule(ctx, `
		UPDATE schedules SET
			last_window_start = CASE WHEN container_name = ?1 THEN last_window_start END,
			opened = CASE WHEN container_name = ?1 THEN opened ELSE 0 END,
			container_name = ?1, action = ?2, days = ?3, start_minute = ?4, end_minute = ?5
		WHERE id = ?6`,
		schedule.ContainerName, schedule.Action, schedule.Days,
		schedule.StartMinute, schedule.EndMinute, schedule.ID)
}

func (s *Store) SetScheduleEnabled(ctx context.Context, id int64, enabled bool) error {
	return s.changeSchedule(ctx, `UPDATE schedules SET enabled = ? WHERE id = ?`, enabled, id)
}

// SaveScheduleProgress grava só o andamento da janela. Nada muda se o horário
// passou para outro container nesse meio-tempo.
func (s *Store) SaveScheduleProgress(ctx context.Context, schedule Schedule) error {
	var start *int64
	if schedule.LastWindowStart != nil {
		unix := schedule.LastWindowStart.Unix()
		start = &unix
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET last_window_start = ?, opened = ?
		WHERE id = ? AND container_name = ?`,
		start, schedule.Opened, schedule.ID, schedule.ContainerName)

	return err
}

// ReleaseSchedules faz a agenda deixar o container em paz até a próxima janela.
func (s *Store) ReleaseSchedules(ctx context.Context, containerName string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE schedules SET opened = 0 WHERE container_name = ?`, containerName)

	return err
}

func (s *Store) DeleteSchedule(ctx context.Context, id int64) error {
	return s.changeSchedule(ctx, `DELETE FROM schedules WHERE id = ?`, id)
}

func (s *Store) changeSchedule(ctx context.Context, query string, args ...any) error {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}

	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return ErrNotFound
	}

	return err
}

func scanSchedule(row interface{ Scan(...any) error }) (Schedule, error) {
	var schedule Schedule
	var lastWindowStart sql.NullInt64

	err := row.Scan(
		&schedule.ID, &schedule.ContainerName, &schedule.Action, &schedule.Days,
		&schedule.StartMinute, &schedule.EndMinute, &schedule.Enabled,
		&lastWindowStart, &schedule.Opened,
	)
	if err != nil {
		return Schedule{}, err
	}

	if lastWindowStart.Valid {
		start := time.Unix(lastWindowStart.Int64, 0)
		schedule.LastWindowStart = &start
	}

	return schedule, nil
}
