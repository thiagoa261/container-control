package schedule

import (
	"strings"
	"time"
)

// Week lista os dias começando pela segunda.
var Week = []time.Weekday{
	time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday,
}

var dayNames = [...]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

func DayName(day time.Weekday) string {
	return dayNames[day]
}

func DescribeDays(days uint8) string {
	var names []string
	first, last := -1, -1

	for i, day := range Week {
		if days&(1<<day) == 0 {
			continue
		}

		if first < 0 {
			first = i
		}

		last = i
		names = append(names, DayName(day))
	}

	consecutive := last-first+1 == len(names)

	switch {
	case len(names) == len(Week):
		return "todos os dias"
	case consecutive && len(names) > 2:
		return names[0] + " a " + names[len(names)-1]
	case days == 1<<time.Saturday|1<<time.Sunday:
		return "sáb e dom"
	default:
		return strings.Join(names, ", ")
	}
}
