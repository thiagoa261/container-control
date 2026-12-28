package schedule

import (
	"context"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/store"
)

// OverlapError indica o horário do mesmo container que cruza com o novo.
type OverlapError struct {
	Other Schedule
}

func (e *OverlapError) Error() string {
	return "já existe um horário que cruza com este: " +
		DescribeDays(e.Other.Days) + ", " + Clock(e.Other.StartMinute) + " às " + Clock(e.Other.EndMinute)
}

// Book reúne as regras para mudar a agenda, usadas pelas telas e pelo MCP.
type Book struct {
	store      *store.Store
	containers *containers.Service
	location   *time.Location
}

func NewBook(db *store.Store, service *containers.Service, location *time.Location) *Book {
	return &Book{store: db, containers: service, location: location}
}

// CheckContainer diz se o container existe e pode ter horários.
func (b *Book) CheckContainer(ctx context.Context, name string) error {
	_, err := b.target(ctx, name)

	return err
}

func (b *Book) target(ctx context.Context, name string) (docker.Container, error) {
	target, err := b.containers.Get(ctx, name)
	if err == nil && target.Protected {
		err = containers.ErrProtected
	}

	return target, err
}

// Save cria o horário quando ele não tem ID e devolve como ficou.
func (b *Book) Save(ctx context.Context, item Schedule) (Schedule, error) {
	target, err := b.target(ctx, item.ContainerName)
	if err != nil {
		return Schedule{}, err
	}

	item.ContainerName = target.Name

	existing, err := b.store.Schedules(ctx)
	if err != nil {
		return Schedule{}, err
	}

	for _, other := range existing {
		if other.ID != item.ID && other.ContainerName == item.ContainerName && Overlaps(item, other) {
			return Schedule{}, &OverlapError{Other: other}
		}
	}

	if item.ID == 0 {
		item.ID, err = b.store.AddSchedule(ctx, item)
	} else {
		err = b.store.UpdateSchedule(ctx, item)
	}

	if err != nil {
		return Schedule{}, err
	}

	b.containers.Refresh()

	return b.store.Schedule(ctx, item.ID)
}

func (b *Book) SetEnabled(ctx context.Context, item Schedule, enabled bool) error {
	// Religado na mesma janela, o horário continua de onde parou. Depois dela, começa do zero,
	// para não iniciar um container que ficou parado por escolha.
	if enabled && !item.Enabled && !Handled(item, time.Now().In(b.location)) {
		item.LastWindowStart, item.Opened = nil, false

		if err := b.store.SaveScheduleProgress(ctx, item); err != nil {
			return err
		}
	}

	if err := b.store.SetScheduleEnabled(ctx, item.ID, enabled); err != nil {
		return err
	}

	b.containers.Refresh()

	return nil
}

func (b *Book) Delete(ctx context.Context, id int64) error {
	if err := b.store.DeleteSchedule(ctx, id); err != nil {
		return err
	}

	b.containers.Refresh()

	return nil
}
