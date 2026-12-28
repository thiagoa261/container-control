package views

import (
	"fmt"
	"net/url"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

type HistoryData struct {
	Shell      Shell
	Actions    []store.Action
	Containers []string
	Filter     string
	Now        time.Time
	// PreviousDay é o último dia já mostrado, para não repetir o título ao carregar mais.
	PreviousDay string
	HasMore     bool
}

type historyDay struct {
	Title   string
	Actions []store.Action
}

func dayKey(at time.Time) string {
	return at.Format(time.DateOnly)
}

func groupByDay(data HistoryData) []historyDay {
	var days []historyDay
	previous := data.PreviousDay

	for _, action := range data.Actions {
		at := action.CreatedAt.In(data.Now.Location())

		if key := dayKey(at); key != previous || len(days) == 0 {
			title := dayTitle(at, data.Now)
			if key == data.PreviousDay {
				title = ""
			}

			days = append(days, historyDay{Title: title})
			previous = key
		}

		last := &days[len(days)-1]
		last.Actions = append(last.Actions, action)
	}

	return days
}

func dayTitle(at, now time.Time) string {
	months := [...]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

	switch {
	case sameDay(at, now):
		return "Hoje"
	case sameDay(at, now.AddDate(0, 0, -1)):
		return "Ontem"
	default:
		return fmt.Sprintf("%d de %s", at.Day(), months[at.Month()-1])
	}
}

func moreURL(data HistoryData) string {
	last := data.Actions[len(data.Actions)-1]

	query := url.Values{
		"before": {fmt.Sprint(last.ID)},
		"day":    {dayKey(last.CreatedAt.In(data.Now.Location()))},
	}

	if data.Filter != "" {
		query.Set("container", data.Filter)
	}

	return "/history?" + query.Encode()
}

func actionResult(action store.Action) string {
	done := map[string][2]string{
		"start":    {"Iniciou", "iniciar"},
		"stop":     {"Parou", "parar"},
		"pause":    {"Pausou", "pausar"},
		"unpause":  {"Retomou", "retomar"},
		"restart":  {"Reiniciou", "reiniciar"},
		"recreate": {"Recriou", "recriar"},
	}[action.Action]

	if action.OK {
		return done[0]
	}

	return "Falhou ao " + done[1]
}

func actorName(action store.Action) string {
	if action.Origin == "schedule" {
		return "Agenda"
	}

	if action.TokenName != "" {
		return action.TokenName + ", por MCP"
	}

	return action.Username
}
