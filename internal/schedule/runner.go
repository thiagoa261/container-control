package schedule

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/store"
)

const (
	tickInterval        = 30 * time.Second
	cleanupInterval     = 24 * time.Hour
	actionRetentionDays = 90
)

type Runner struct {
	store      *store.Store
	containers *containers.Service
	location   *time.Location

	// failing guarda os horários cuja última tentativa falhou.
	failing map[int64]bool
}

func NewRunner(db *store.Store, service *containers.Service, location *time.Location) *Runner {
	return &Runner{
		store:      db,
		containers: service,
		location:   location,
		failing:    map[int64]bool{},
	}
}

func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	var lastCleanup time.Time

	for {
		now := time.Now()
		r.Tick(ctx, now)

		if now.Sub(lastCleanup) >= cleanupInterval {
			r.cleanup(ctx, now)
			lastCleanup = now
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick compara cada horário com o relógio e age sobre o que estiver pendente.
func (r *Runner) Tick(ctx context.Context, now time.Time) {
	now = now.In(r.location)

	list, err := r.store.Schedules(ctx)
	if err != nil {
		slog.Error("falha ao ler a agenda", "erro", err)
		return
	}

	// Religar vem antes de parar: quando um horário termina no minuto em que
	// outro começa, o container precisa acabar parado.
	for _, s := range list {
		r.closeWindow(ctx, s.ID, now)
	}

	for _, s := range list {
		r.openWindow(ctx, s.ID, now)
	}
}

// reload lê o horário de novo, porque parar um container demora e
// ele pode ter sido alterado, desligado ou excluído enquanto isso.
func (r *Runner) reload(ctx context.Context, id int64) (Schedule, bool) {
	s, err := r.store.Schedule(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			slog.Error("falha ao ler a agenda", "erro", err)
		}

		return Schedule{}, false
	}

	return s, s.Enabled
}

func (r *Runner) openWindow(ctx context.Context, id int64, now time.Time) {
	s, ok := r.reload(ctx, id)
	if !ok {
		return
	}

	start, _, inside := Current(s, now)
	if !inside || s.LastWindowStart != nil && s.LastWindowStart.Equal(start) {
		return
	}

	target, err := r.containers.Get(ctx, s.ContainerName)
	if err != nil || target.Protected {
		return
	}

	if target.State == "running" || target.State == "restarting" {
		// Gravado antes de parar: se o painel cair no meio, o container ainda volta no fim.
		if !s.Opened {
			s.Opened = true
			r.save(ctx, s)
		}

		if !r.run(ctx, s, s.Action) {
			return
		}
	}

	s.LastWindowStart = &start
	r.save(ctx, s)
}

func (r *Runner) closeWindow(ctx context.Context, id int64, now time.Time) {
	s, ok := r.reload(ctx, id)
	if !ok || !s.Opened {
		return
	}

	if _, _, inside := Current(s, now); inside {
		return
	}

	target, err := r.containers.Get(ctx, s.ContainerName)
	if err != nil && !errors.Is(err, containers.ErrNotFound) {
		return
	}

	action := "start"
	if target.State == "paused" {
		action = "unpause"
	}

	stopped := err == nil && target.State != "running"
	if stopped && !r.run(ctx, s, action) {
		return
	}

	s.Opened = false
	r.save(ctx, s)
}

func (r *Runner) run(ctx context.Context, s Schedule, action string) bool {
	actor := containers.Actor{Origin: containers.OriginSchedule, Retrying: r.failing[s.ID]}

	err := r.containers.Run(ctx, s.ContainerName, action, actor)
	if errors.Is(err, containers.ErrBusy) {
		return false
	}

	if err != nil {
		if !r.failing[s.ID] {
			slog.Warn("a agenda não conseguiu agir", "container", s.ContainerName, "acao", action, "erro", err)
		}

		r.failing[s.ID] = true

		return false
	}

	delete(r.failing, s.ID)

	return true
}

func (r *Runner) save(ctx context.Context, s Schedule) {
	// O desligamento do painel não pode perder o que acabou de ser feito.
	ctx = context.WithoutCancel(ctx)

	if err := r.store.SaveScheduleProgress(ctx, s); err != nil {
		slog.Error("falha ao gravar a agenda", "container", s.ContainerName, "erro", err)
	}

	r.containers.Refresh()
}

func (r *Runner) cleanup(ctx context.Context, now time.Time) {
	limit := now.AddDate(0, 0, -actionRetentionDays)

	err := errors.Join(
		r.store.DeleteActionsBefore(ctx, limit),
		r.store.DeleteExpiredSessions(ctx, now),
	)
	if err != nil {
		slog.Error("falha ao limpar registros antigos", "erro", err)
	}
}
