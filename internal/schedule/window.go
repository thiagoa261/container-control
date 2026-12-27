package schedule

import (
	"cmp"
	"slices"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

const minutesPerWeek = 7 * MinutesPerDay

type Schedule = store.Schedule

// Current devolve a janela que contém now, se houver.
func Current(s Schedule, now time.Time) (start, end time.Time, ok bool) {
	// Uma janela que passa da meia-noite pode ter começado ontem.
	for _, daysAgo := range []int{0, 1} {
		day := now.AddDate(0, 0, -daysAgo)
		if !runsOn(s, day.Weekday()) {
			continue
		}

		start = atMinute(day, s.StartMinute)
		end = atMinute(day, s.StartMinute+duration(s))

		if !now.Before(start) && now.Before(end) {
			return start, end, true
		}
	}

	return time.Time{}, time.Time{}, false
}

// Overlaps compara as janelas ao longo da semana inteira.
func Overlaps(a, b Schedule) bool {
	for _, startA := range weeklyStarts(a) {
		for _, startB := range weeklyStarts(b) {
			// Distância de um início até o outro, dando a volta na semana.
			fromA := (startB - startA + minutesPerWeek) % minutesPerWeek
			fromB := (startA - startB + minutesPerWeek) % minutesPerWeek

			if fromA < duration(a) || fromB < duration(b) {
				return true
			}
		}
	}

	return false
}

// Spans devolve os trechos do dia cobertos pelos horários ligados.
func Spans(list []Schedule, day time.Weekday) []Span {
	var spans []Span

	for _, s := range list {
		if !s.Enabled {
			continue
		}

		crossesMidnight := s.EndMinute < s.StartMinute

		if runsOn(s, day) {
			end := s.EndMinute
			if crossesMidnight {
				end = MinutesPerDay
			}

			spans = append(spans, Span{Start: s.StartMinute, End: end})
		}

		if crossesMidnight && s.EndMinute > 0 && runsOn(s, (day+6)%7) {
			spans = append(spans, Span{Start: 0, End: s.EndMinute})
		}
	}

	slices.SortFunc(spans, func(a, b Span) int { return cmp.Compare(a.Start, b.Start) })

	return spans
}

func runsOn(s Schedule, day time.Weekday) bool {
	return s.Days&(1<<day) != 0
}

func duration(s Schedule) int {
	return (s.EndMinute - s.StartMinute + MinutesPerDay) % MinutesPerDay
}

func weeklyStarts(s Schedule) []int {
	var starts []int

	for day := time.Sunday; day <= time.Saturday; day++ {
		if runsOn(s, day) {
			starts = append(starts, int(day)*MinutesPerDay+s.StartMinute)
		}
	}

	return starts
}

func atMinute(day time.Time, minute int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minute, 0, 0, day.Location())
}

// Next devolve o próximo início depois de now.
func Next(s Schedule, now time.Time) time.Time {
	for daysAhead := range 8 {
		day := now.AddDate(0, 0, daysAhead)
		start := atMinute(day, s.StartMinute)

		if runsOn(s, day.Weekday()) && start.After(now) {
			return start
		}
	}

	return time.Time{}
}

// Handled diz se a janela aberta agora já foi tratada pela agenda.
func Handled(s Schedule, now time.Time) bool {
	start, _, inside := Current(s, now)

	return inside && s.LastWindowStart != nil && !s.LastWindowStart.Before(start)
}
