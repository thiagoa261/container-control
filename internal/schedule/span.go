package schedule

import (
	"errors"
	"fmt"
	"time"
)

const MinutesPerDay = 24 * 60

// Span é um trecho do dia, em minutos a partir da meia-noite.
type Span struct {
	Start int
	End   int
}

func (s Span) String() string {
	return fmt.Sprintf("das %s às %s", Clock(s.Start), Clock(s.End))
}

func Clock(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// ParseClock é o inverso de Clock.
func ParseClock(value string) (int, error) {
	at, err := time.Parse("15:04", value)
	if err != nil {
		return 0, errors.New("use um horário entre 00:00 e 23:59")
	}

	return at.Hour()*60 + at.Minute(), nil
}
