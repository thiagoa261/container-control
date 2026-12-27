package web

import (
	"net/http"
	"strconv"
	"time"

	"github.com/thiagoa261/container-control/internal/web/views"
)

const historyPageSize = 50

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)

	data := views.HistoryData{
		Shell:       s.shell(r, "/history"),
		Filter:      query.Get("container"),
		PreviousDay: query.Get("day"),
		Now:         time.Now().In(s.Location),
	}

	// Uma linha a mais diz se ainda há o que carregar.
	actions, err := s.Store.Actions(r.Context(), data.Filter, before, historyPageSize+1)
	if err != nil {
		s.fail(w, err)
		return
	}

	data.HasMore = len(actions) > historyPageSize
	data.Actions = actions[:min(len(actions), historyPageSize)]

	if before > 0 {
		s.render(w, r, http.StatusOK, views.HistoryRows(data))
		return
	}

	if data.Containers, err = s.Store.ActionContainers(r.Context()); err != nil {
		s.fail(w, err)
		return
	}

	s.render(w, r, http.StatusOK, views.History(data))
}
