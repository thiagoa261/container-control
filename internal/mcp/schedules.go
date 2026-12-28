package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
)

var errNoSchedule = errors.New("este horário não existe; use list_schedules para ver os ids")

func (t *tools) addScheduleChanges(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "create_schedule",
		Description: "Cria um horário em que a agenda para ou pausa um container e o traz de volta no fim.",
		Annotations: changes(false),
	}, t.createSchedule)

	sdk.AddTool(server, &sdk.Tool{
		Name:        "update_schedule",
		Description: "Muda um horário da agenda. Informe só o que muda.",
		Annotations: changes(true),
	}, t.updateSchedule)

	sdk.AddTool(server, &sdk.Tool{
		Name:        "set_schedule_enabled",
		Description: "Liga ou desliga um horário da agenda, sem apagá-lo.",
		Annotations: changes(true),
	}, t.setScheduleEnabled)

	sdk.AddTool(server, &sdk.Tool{
		Name:        "delete_schedule",
		Description: "Exclui um horário da agenda.",
		Annotations: changes(true),
	}, t.deleteSchedule)
}

type scheduleInfo struct {
	ID        int64    `json:"id"`
	Container string   `json:"container"`
	Action    string   `json:"action" jsonschema:"stop para parar, pause para pausar"`
	Days      []string `json:"days"`
	Start     string   `json:"start" jsonschema:"quando o container para"`
	End       string   `json:"end" jsonschema:"quando o container volta; menor que o início significa o dia seguinte"`
	Enabled   bool     `json:"enabled"`
	Stopped   bool     `json:"stopped_by_schedule" jsonschema:"verdadeiro se a agenda deixou o container parado agora"`
}

type scheduleList struct {
	TimeZone  string         `json:"time_zone"`
	Schedules []scheduleInfo `json:"schedules"`
}

func (t *tools) listSchedules(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, scheduleList, error) {
	found, err := t.Store.Schedules(ctx)
	if err != nil {
		return nil, scheduleList{}, err
	}

	list := scheduleList{TimeZone: t.Location.String(), Schedules: []scheduleInfo{}}
	for _, item := range found {
		list.Schedules = append(list.Schedules, describe(item))
	}

	return nil, list, nil
}

type createInput struct {
	Container string   `json:"container" jsonschema:"nome do container"`
	Action    string   `json:"action" jsonschema:"stop para parar, pause para pausar"`
	Days      []string `json:"days" jsonschema:"dias em que a parada começa: seg, ter, qua, qui, sex, sáb, dom"`
	Start     string   `json:"start" jsonschema:"quando parar, como 23:59"`
	End       string   `json:"end" jsonschema:"quando voltar, como 07:00; pode ser no dia seguinte"`
}

func (t *tools) createSchedule(ctx context.Context, _ *sdk.CallToolRequest, in createInput) (*sdk.CallToolResult, scheduleInfo, error) {
	return t.save(ctx, schedule.Schedule{Enabled: true}, updateInput{
		Container: &in.Container,
		Action:    &in.Action,
		Days:      &in.Days,
		Start:     &in.Start,
		End:       &in.End,
	})
}

type updateInput struct {
	ID        int64     `json:"id" jsonschema:"id do horário, de list_schedules"`
	Container *string   `json:"container,omitempty" jsonschema:"nome do container"`
	Action    *string   `json:"action,omitempty" jsonschema:"stop para parar, pause para pausar"`
	Days      *[]string `json:"days,omitempty" jsonschema:"dias em que a parada começa: seg, ter, qua, qui, sex, sáb, dom"`
	Start     *string   `json:"start,omitempty" jsonschema:"quando parar, como 23:59"`
	End       *string   `json:"end,omitempty" jsonschema:"quando voltar, como 07:00; pode ser no dia seguinte"`
}

func (t *tools) updateSchedule(ctx context.Context, _ *sdk.CallToolRequest, in updateInput) (*sdk.CallToolResult, scheduleInfo, error) {
	item, err := t.find(ctx, in.ID)
	if err != nil {
		return nil, scheduleInfo{}, err
	}

	return t.save(ctx, item, in)
}

func (t *tools) save(ctx context.Context, item schedule.Schedule, in updateInput) (*sdk.CallToolResult, scheduleInfo, error) {
	if err := apply(&item, in); err != nil {
		return nil, scheduleInfo{}, err
	}

	saved, err := t.Book.Save(ctx, item)
	if err != nil {
		return nil, scheduleInfo{}, err
	}

	return nil, describe(saved), nil
}

// apply troca só os campos informados e confere o resultado.
func apply(item *schedule.Schedule, in updateInput) error {
	if in.Container != nil {
		item.ContainerName = *in.Container
	}

	if in.Action != nil {
		item.Action = *in.Action
	}

	if in.Days != nil {
		days, err := parseDays(*in.Days)
		if err != nil {
			return err
		}

		item.Days = days
	}

	var err error
	if in.Start != nil {
		if item.StartMinute, err = schedule.ParseClock(*in.Start); err != nil {
			return err
		}
	}

	if in.End != nil {
		if item.EndMinute, err = schedule.ParseClock(*in.End); err != nil {
			return err
		}
	}

	switch {
	case item.Action != "stop" && item.Action != "pause":
		return errors.New("a ação precisa ser stop ou pause")
	case item.Days == 0:
		return errors.New("escolha pelo menos um dia")
	case item.StartMinute == item.EndMinute:
		return errors.New("o fim precisa ser diferente do início")
	default:
		return nil
	}
}

type enabledInput struct {
	ID      int64 `json:"id" jsonschema:"id do horário, de list_schedules"`
	Enabled bool  `json:"enabled"`
}

func (t *tools) setScheduleEnabled(ctx context.Context, _ *sdk.CallToolRequest, in enabledInput) (*sdk.CallToolResult, message, error) {
	item, err := t.find(ctx, in.ID)
	if err != nil {
		return nil, message{}, err
	}

	if err := t.Book.SetEnabled(ctx, item, in.Enabled); err != nil {
		return nil, message{}, err
	}

	if in.Enabled {
		return nil, message{"Horário ligado"}, nil
	}

	return nil, message{"Horário desligado" + stillStopped(item)}, nil
}

type scheduleInput struct {
	ID int64 `json:"id" jsonschema:"id do horário, de list_schedules"`
}

func (t *tools) deleteSchedule(ctx context.Context, _ *sdk.CallToolRequest, in scheduleInput) (*sdk.CallToolResult, message, error) {
	item, err := t.find(ctx, in.ID)
	if err != nil {
		return nil, message{}, err
	}

	if err := t.Book.Delete(ctx, item.ID); err != nil {
		return nil, message{}, err
	}

	return nil, message{"Horário excluído" + stillStopped(item)}, nil
}

// stillStopped avisa que ninguém mais vai religar o container.
func stillStopped(item schedule.Schedule) string {
	if !item.Enabled || !item.Opened {
		return ""
	}

	return ". " + item.ContainerName + " continua parado, porque a agenda não vai mais trazê-lo de volta"
}

func (t *tools) find(ctx context.Context, id int64) (schedule.Schedule, error) {
	item, err := t.Store.Schedule(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return item, errNoSchedule
	}

	return item, err
}

func describe(item schedule.Schedule) scheduleInfo {
	var days []string
	for _, day := range schedule.Week {
		if item.Days&(1<<day) != 0 {
			days = append(days, schedule.DayName(day))
		}
	}

	return scheduleInfo{
		ID:        item.ID,
		Container: item.ContainerName,
		Action:    item.Action,
		Days:      days,
		Start:     schedule.Clock(item.StartMinute),
		End:       schedule.Clock(item.EndMinute),
		Enabled:   item.Enabled,
		Stopped:   item.Enabled && item.Opened,
	}
}

func parseDays(names []string) (uint8, error) {
	var days uint8

	for _, name := range names {
		i := slices.IndexFunc(schedule.Week, func(day time.Weekday) bool { return schedule.DayName(day) == name })
		if i < 0 {
			return 0, fmt.Errorf("dia inválido: %q; use seg, ter, qua, qui, sex, sáb ou dom", name)
		}

		days |= 1 << schedule.Week[i]
	}

	return days, nil
}
