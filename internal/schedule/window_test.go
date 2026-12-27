package schedule

import (
	"slices"
	"testing"
	"time"
)

const (
	sunday   = 1 << time.Sunday
	friday   = 1 << time.Friday
	saturday = 1 << time.Saturday
	everyDay = 1<<7 - 1
)

// at monta um horário na semana de domingo, 3 de janeiro de 2027.
func at(day time.Weekday, hour, minute int) time.Time {
	return time.Date(2027, 1, 3+int(day), hour, minute, 0, 0, time.UTC)
}

func window(days uint8, startHour, endHour int) Schedule {
	return Schedule{Days: days, StartMinute: startHour * 60, EndMinute: endHour * 60, Enabled: true}
}

func TestCurrentCrossesMidnight(t *testing.T) {
	s := window(friday, 22, 6)

	cases := []struct {
		now  time.Time
		want bool
	}{
		{at(time.Friday, 5, 0), false},
		{at(time.Friday, 21, 59), false},
		{at(time.Friday, 22, 0), true},
		{at(time.Saturday, 5, 59), true},
		{at(time.Saturday, 6, 0), false},
		{at(time.Saturday, 22, 30), false},
	}

	for _, c := range cases {
		start, end, ok := Current(s, c.now)
		if ok != c.want {
			t.Errorf("%s: dentro = %v", c.now, ok)
		}

		if ok && (!start.Equal(at(time.Friday, 22, 0)) || !end.Equal(at(time.Saturday, 6, 0))) {
			t.Errorf("%s: janela de %s a %s", c.now, start, end)
		}
	}
}

func TestCurrentAlmostWholeDay(t *testing.T) {
	s := Schedule{Days: everyDay, StartMinute: 0, EndMinute: 1439}

	if _, _, ok := Current(s, at(time.Monday, 23, 58)); !ok {
		t.Error("23:58 deveria estar dentro")
	}

	if _, _, ok := Current(s, at(time.Monday, 23, 59)); ok {
		t.Error("23:59 deveria estar fora")
	}
}

func TestOverlaps(t *testing.T) {
	cases := []struct {
		name string
		a, b Schedule
		want bool
	}{
		{"sábado à noite e domingo cedo", window(saturday, 22, 6), window(sunday, 5, 7), true},
		{"encostados", window(friday, 8, 10), window(friday, 10, 12), false},
		{"dias diferentes", window(friday, 8, 10), window(saturday, 8, 10), false},
		{"um dentro do outro", window(everyDay, 8, 18), window(friday, 10, 11), true},
	}

	for _, c := range cases {
		if Overlaps(c.a, c.b) != c.want || Overlaps(c.b, c.a) != c.want {
			t.Errorf("%s: esperado %v", c.name, c.want)
		}
	}
}

func TestSpans(t *testing.T) {
	disabled := window(everyDay, 12, 13)
	disabled.Enabled = false

	list := []Schedule{window(saturday, 14, 15), window(friday, 22, 6), disabled}

	if got := Spans(list, time.Saturday); !slices.Equal(got, []Span{{0, 360}, {840, 900}}) {
		t.Errorf("sábado = %v", got)
	}

	if got := Spans(list, time.Friday); !slices.Equal(got, []Span{{1320, 1440}}) {
		t.Errorf("sexta = %v", got)
	}

	if got := Spans([]Schedule{window(friday, 22, 0)}, time.Saturday); len(got) != 0 {
		t.Errorf("quem termina à meia-noite não entra no dia seguinte: %v", got)
	}
}

func TestNext(t *testing.T) {
	s := window(friday, 22, 6)

	cases := []struct{ now, want time.Time }{
		{at(time.Friday, 21, 0), at(time.Friday, 22, 0)},
		{at(time.Friday, 22, 0), at(time.Friday, 22, 0).AddDate(0, 0, 7)},
		{at(time.Sunday, 9, 0), at(time.Friday, 22, 0)},
	}

	for _, c := range cases {
		if got := Next(s, c.now); !got.Equal(c.want) {
			t.Errorf("depois de %s = %s", c.now, got)
		}
	}
}

func TestDescribeDays(t *testing.T) {
	for want, days := range map[string]uint8{
		"todos os dias": everyDay,
		"seg a sex":     0b0111110,
		"sáb e dom":     saturday | sunday,
		"sex":           friday,
		"seg, qua, sex": 0b0101010,
	} {
		if got := DescribeDays(days); got != want {
			t.Errorf("%07b = %q, esperado %q", days, got, want)
		}
	}
}
