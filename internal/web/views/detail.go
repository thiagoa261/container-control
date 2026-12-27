package views

import (
	"strings"
	"time"

	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
)

type DetailData struct {
	Shell     Shell
	Name      string
	Row       ContainerRow
	Schedules []schedule.Schedule
	Actions   []store.Action
	Now       time.Time

	// Problem explica por que não há o que mostrar.
	Problem string
}

func detailFinding(row ContainerRow, now time.Time) string {
	label := stateLabel(row)
	if row.Pending != "" {
		return label
	}

	detail := stateDetail(row, now)
	if detail == "" {
		return label
	}

	if row.ReturnsAt.IsZero() && !row.Failed() {
		return label + " " + detail
	}

	return label + ", " + strings.ToLower(detail[:1]) + detail[1:]
}

func detailActions(state string) []actionItem {
	primary, others := actionsFor(state)
	if primary == nil {
		return others
	}

	return append([]actionItem{*primary}, others...)
}

func actionWhen(at, now time.Time) string {
	at = at.In(now.Location())

	return strings.ToLower(dayTitle(at, now)) + ", " + at.Format("15:04")
}
