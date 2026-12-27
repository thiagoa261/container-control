package web

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/web/views"
)

func (s *server) containersPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.Containers(s.containersData(r)))
}

func (s *server) containersPartial(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.ContainerList(s.containersData(r)))
}

func (s *server) containersData(r *http.Request) views.ContainersData {
	data := views.ContainersData{
		Shell: s.shell(r, "/"),
		Now:   time.Now().In(s.Location),
	}

	found, err := s.Containers.List(r.Context())
	if err != nil {
		slog.Warn("falha ao listar os containers", "erro", err)
		data.Unavailable = true

		return data
	}

	agenda, err := s.Store.Schedules(r.Context())
	if err != nil {
		slog.Error("falha ao ler a agenda", "erro", err)
	}

	for _, c := range found {
		data.Rows = append(data.Rows, s.containerRow(c, agenda, data.Now))
	}

	return data
}

func (s *server) containerRow(c docker.Container, agenda []schedule.Schedule, now time.Time) views.ContainerRow {
	row := views.ContainerRow{
		Container: c,
		Pending:   s.Containers.Pending(c.Name),
	}

	own := slices.DeleteFunc(slices.Clone(agenda), func(item schedule.Schedule) bool {
		return item.ContainerName != c.Name
	})
	row.Spans = schedule.Spans(own, now.Weekday())

	for _, item := range own {
		_, end, inside := schedule.Current(item, now)

		if inside && item.Enabled && item.Opened && c.State != "running" {
			row.ReturnsAt = end
		}
	}

	return row
}

func (s *server) confirmAction(w http.ResponseWriter, r *http.Request) {
	found, err := s.Containers.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		s.failAction(w, r, err)
		return
	}

	confirmation, ok := views.ConfirmationFor(r.PathValue("action"), found.Name)
	if !ok {
		s.failAction(w, r, containers.ErrInvalidAction)
		return
	}

	s.render(w, r, http.StatusOK, views.ConfirmDialog(found.Name, confirmation))
}

func (s *server) runAction(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	actor := containers.Actor{
		Origin:   containers.OriginManual,
		Username: currentUser(r.Context()).Username,
	}

	var err error
	if action == "recreate" {
		err = s.Containers.Recreate(r.Context(), name, r.FormValue("pull") == "1", actor)
	} else {
		err = s.Containers.Run(r.Context(), name, action, actor)
	}

	if err != nil {
		s.failAction(w, r, err)
		return
	}

	w.Header().Set("HX-Trigger", "containers-changed")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) failAction(w http.ResponseWriter, r *http.Request, err error) {
	status, message := http.StatusBadGateway, "O Docker recusou a ação: "+err.Error()

	switch {
	case errors.Is(err, containers.ErrUnavailable):
		message = "Não foi possível falar com o Docker"
	case errors.Is(err, containers.ErrProtected):
		status, message = http.StatusForbidden, "Este container não aceita ações pelo painel"
	case errors.Is(err, containers.ErrNotFound):
		status, message = http.StatusNotFound, "Este container não existe mais"
	case errors.Is(err, containers.ErrInvalidAction):
		status, message = http.StatusNotFound, "Ação inválida"
	case errors.Is(err, containers.ErrBusy):
		status, message = http.StatusConflict, "Já existe uma ação em andamento neste container"
	}

	s.render(w, r, status, views.Notice(message))
}

func (s *server) shell(r *http.Request, current string) views.Shell {
	return views.Shell{
		ServerName: s.ServerName,
		Username:   currentUser(r.Context()).Username,
		Current:    current,
	}
}
