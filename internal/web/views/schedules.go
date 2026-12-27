package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/thiagoa261/container-control/internal/schedule"
)

type ScheduleRow struct {
	schedule.Schedule
	Missing bool
}

type SchedulesData struct {
	Shell Shell
	Rows  []ScheduleRow
	Now   time.Time
}

// ScheduleForm guarda o que foi digitado, para devolver igual quando houver erro.
type ScheduleForm struct {
	ID         int64
	Container  string
	Action     string
	Days       uint8
	Start      string
	End        string
	Containers []string
	Errors     map[string]string
}

type PreviewData struct {
	Spans []schedule.Span
	Text  string
	Now   time.Time
}

func Interval(s schedule.Schedule) string {
	return schedule.Clock(s.StartMinute) + " às " + schedule.Clock(s.EndMinute)
}

func DescribeSchedule(s schedule.Schedule) string {
	return schedule.DescribeDays(s.Days) + ", " + Interval(s)
}

// daySpans desenha um dia típico do horário, sem depender do dia da semana.
func daySpans(s schedule.Schedule) []schedule.Span {
	s.Days, s.Enabled = 127, true

	return schedule.Spans([]schedule.Schedule{s}, time.Monday)
}

func scheduleStatus(row ScheduleRow, now time.Time) string {
	switch {
	case row.Missing:
		return "Container não encontrado"
	case !row.Enabled:
		return "Desligado"
	}

	if _, end, inside := schedule.Current(row.Schedule, now); inside && row.Opened && schedule.Handled(row.Schedule, now) {
		return stoppedWord(row.Action) + " agora, volta " + When(end, now)
	}

	return futureWord(row.Action) + " " + When(schedule.Next(row.Schedule, now), now)
}

// SchedulesSummary responde o que vai parar, e quando.
func SchedulesSummary(rows []ScheduleRow, now time.Time) string {
	var first ScheduleRow
	var next time.Time

	for _, row := range rows {
		if row.Missing || !row.Enabled {
			continue
		}

		if _, end, inside := schedule.Current(row.Schedule, now); inside && row.Opened && schedule.Handled(row.Schedule, now) {
			return fmt.Sprintf("%s está %s e volta %s", row.ContainerName, strings.ToLower(stoppedWord(row.Action)), When(end, now))
		}

		start := schedule.Next(row.Schedule, now)
		if next.IsZero() || start.Before(next) {
			first, next = row, start
		}
	}

	if next.IsZero() {
		return "Nenhuma parada programada"
	}

	return fmt.Sprintf("%s %s %s", first.ContainerName, strings.ToLower(futureWord(first.Action)), When(next, now))
}

// When escreve um horário futuro do jeito que se fala: "hoje às 22:00", "sex às 22:00".
func When(at, now time.Time) string {
	clock := at.Format("15:04")

	switch {
	case sameDay(at, now):
		return "hoje às " + clock
	case sameDay(at, now.AddDate(0, 0, 1)):
		return "amanhã às " + clock
	default:
		return schedule.DayName(at.Weekday()) + " às " + clock
	}
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

func stoppedWord(action string) string {
	if action == "pause" {
		return "Pausado"
	}

	return "Parado"
}

func futureWord(action string) string {
	return "Vai " + strings.ToLower(actionLabel(action))
}

func actionLabel(action string) string {
	if action == "pause" {
		return "Pausar"
	}

	return "Parar"
}
