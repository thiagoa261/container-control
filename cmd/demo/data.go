package main

import (
	"context"
	"time"

	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
)

// addSampleData cria uma agenda e um histórico para as telas não ficarem vazias.
func addSampleData(ctx context.Context, db *store.Store) error {
	now := time.Now()
	minute := now.Hour()*60 + now.Minute()

	schedules := []store.Schedule{
		{ContainerName: "rl-api", Action: "stop", Days: 0b0111110, StartMinute: 22 * 60, EndMinute: 6 * 60, Enabled: true},
		{ContainerName: "rl-app", Action: "stop", Days: 0b0111110, StartMinute: 22 * 60, EndMinute: 6 * 60, Enabled: true},
		{ContainerName: "pp-app", Action: "stop", Days: 0b1000001, StartMinute: 0, EndMinute: 9 * 60, Enabled: false},
		{ContainerName: "api-antiga", Action: "stop", Days: 127, StartMinute: 60, EndMinute: 5 * 60, Enabled: true},
		{
			ContainerName: "redis",
			Action:        "pause",
			Days:          127,
			StartMinute:   (minute + schedule.MinutesPerDay - 60) % schedule.MinutesPerDay,
			EndMinute:     (minute + 120) % schedule.MinutesPerDay,
			Enabled:       true,
		},
	}

	for _, item := range schedules {
		id, err := db.AddSchedule(ctx, item)
		if err != nil {
			return err
		}

		if item.ContainerName != "redis" {
			continue
		}

		start := now.Add(-time.Hour).Truncate(time.Minute)
		item.ID, item.LastWindowStart, item.Opened = id, &start, true

		if err := db.SaveScheduleProgress(ctx, item); err != nil {
			return err
		}
	}

	for i := 70; i > 0; i-- {
		at := now.Add(-time.Duration(i) * 5 * time.Hour)

		action := store.Action{
			ContainerName: []string{"rl-api", "rl-app", "redis"}[i%3],
			Action:        []string{"stop", "start"}[i%2],
			Origin:        "schedule",
			OK:            true,
			CreatedAt:     at,
		}

		switch i % 7 {
		case 1:
			action.Origin, action.Username, action.Action = "manual", "thiago", "restart"
		case 3:
			action.ContainerName, action.Action = "pp-api", "start"
			action.OK, action.Detail = false, "A porta 3011 já está em uso no servidor"
		}

		if err := db.AddAction(ctx, action); err != nil {
			return err
		}
	}

	return nil
}
