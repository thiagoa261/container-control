package web

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/web/views"
)

const (
	logTail       = 200
	recentActions = 5
)

func (s *server) containerPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	data := views.DetailData{
		Shell: s.shell(r, "/"),
		Name:  name,
		Now:   time.Now().In(s.Location),
	}

	found, err := s.Containers.Get(r.Context(), name)

	switch {
	case errors.Is(err, containers.ErrNotFound) && s.Containers.Pending(name) != "":
		// Durante o recriar, o nome fica livre por alguns instantes.
		found = docker.Container{Name: name}
	case errors.Is(err, containers.ErrNotFound):
		s.showMissingDetail(w, r, http.StatusNotFound, data, "Este container não existe mais")
		return
	case err != nil:
		slog.Warn("falha ao consultar o container", "container", name, "erro", err)
		s.showMissingDetail(w, r, http.StatusBadGateway, data, "Não foi possível falar com o Docker")
		return
	}

	data.Name = found.Name

	agenda, err := s.Store.Schedules(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}

	data.Row = s.containerRow(found, agenda, data.Now)
	data.Schedules = slices.DeleteFunc(agenda, func(item schedule.Schedule) bool {
		return item.ContainerName != found.Name
	})

	if data.Actions, err = s.Store.Actions(r.Context(), found.Name, 0, recentActions); err != nil {
		s.fail(w, err)
		return
	}

	s.render(w, r, http.StatusOK, views.Detail(data))
}

func (s *server) showMissingDetail(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	data views.DetailData,
	message string,
) {
	// O htmx só troca a tela em respostas de sucesso.
	if r.Header.Get("HX-Request") != "" {
		status = http.StatusOK
	}

	data.Problem = message
	s.render(w, r, status, views.Detail(data))
}

func (s *server) containerLogs(w http.ResponseWriter, r *http.Request) {
	lines, err := s.Containers.Logs(r.Context(), r.PathValue("name"), logTail)
	if err != nil {
		s.failAction(w, r, err)
		return
	}

	stream := startStream(w)
	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()

	for {
		message := ": ativo\n\n"

		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
		case line, open := <-lines:
			if !open {
				io.WriteString(w, "event: end\ndata: fim\n\n")
				stream.Flush()

				return
			}

			line.At = line.At.In(s.Location)

			var html strings.Builder
			if err := views.LogLine(line).Render(r.Context(), &html); err != nil {
				return
			}

			message = "data: " + strings.ReplaceAll(html.String(), "\n", " ") + "\n\n"
		}

		if _, err := io.WriteString(w, message); err != nil {
			return
		}

		// Com mais linhas na fila, junta tudo em um envio só.
		if len(lines) > 0 {
			continue
		}

		if err := stream.Flush(); err != nil {
			return
		}
	}
}
