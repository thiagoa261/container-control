package schedule

import "fmt"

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
