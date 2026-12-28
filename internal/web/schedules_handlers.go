package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
	"github.com/thiagoa261/container-control/internal/web/views"
)

const stillStopped = "Continua parado. Inicie manualmente quando quiser."

func (s *server) schedulesPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Schedules(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}

	data := views.SchedulesData{
		Shell: s.shell(r, "/schedules"),
		Now:   time.Now().In(s.Location),
	}

	// Com o Docker fora do ar não dá para saber quem sumiu, então ninguém é marcado.
	found, dockerErr := s.Containers.List(r.Context())
	for _, item := range list {
		exists := slices.ContainsFunc(found, func(c docker.Container) bool { return c.Name == item.ContainerName })

		data.Rows = append(data.Rows, views.ScheduleRow{
			Schedule: item,
			Missing:  dockerErr == nil && !exists,
		})
	}

	s.render(w, r, http.StatusOK, views.Schedules(data))
}

func (s *server) newSchedule(w http.ResponseWriter, r *http.Request) {
	s.showScheduleForm(w, r, http.StatusOK, views.ScheduleForm{
		Action: "stop",
		Days:   0b0111110,
		Start:  "22:00",
		End:    "06:00",
	})
}

func (s *server) editSchedule(w http.ResponseWriter, r *http.Request) {
	item, ok := s.findSchedule(w, r)
	if !ok {
		return
	}

	s.showScheduleForm(w, r, http.StatusOK, views.ScheduleForm{
		ID:        item.ID,
		Container: item.ContainerName,
		Action:    item.Action,
		Days:      item.Days,
		Start:     schedule.Clock(item.StartMinute),
		End:       schedule.Clock(item.EndMinute),
	})
}

func (s *server) createSchedule(w http.ResponseWriter, r *http.Request) {
	s.saveSchedule(w, r, 0)
}

func (s *server) updateSchedule(w http.ResponseWriter, r *http.Request) {
	item, ok := s.findSchedule(w, r)
	if !ok {
		return
	}

	s.saveSchedule(w, r, item.ID)
}

func (s *server) saveSchedule(w http.ResponseWriter, r *http.Request, id int64) {
	if err := r.ParseForm(); err != nil {
		s.render(w, r, http.StatusBadRequest, views.Notice("Formulário inválido"))
		return
	}

	form, item := parseSchedule(r.PostForm)
	form.ID, item.ID, item.Enabled = id, id, true

	err := s.book.CheckContainer(r.Context(), form.Container)

	switch {
	case errors.Is(err, containers.ErrNotFound):
		form.Errors["container"] = "Escolha um container da lista"
	case err != nil:
		s.failAction(w, r, err)
		return
	}

	if len(form.Errors) > 0 {
		s.showScheduleForm(w, r, http.StatusUnprocessableEntity, form)
		return
	}

	_, err = s.book.Save(r.Context(), item)

	var overlap *schedule.OverlapError
	if errors.As(err, &overlap) {
		form.Errors["form"] = "Já existe um horário que cruza com este: " + views.DescribeSchedule(overlap.Other)
		w.Header().Set("HX-Retarget", "#dialog")
		s.showScheduleForm(w, r, http.StatusConflict, form)

		return
	}

	if err != nil {
		s.fail(w, err)
		return
	}

	schedulesChanged(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) previewSchedule(w http.ResponseWriter, r *http.Request) {
	form, item := parseSchedule(r.URL.Query())
	if len(form.Errors) > 0 {
		s.render(w, r, http.StatusOK, views.SchedulePreview(views.PreviewData{}))
		return
	}

	item.Enabled = true
	now := time.Now().In(s.Location)

	data := views.PreviewData{
		Now:  now,
		Text: fmt.Sprintf("Começa %s.", views.When(schedule.Next(item, now), now)),
	}

	if _, end, inside := schedule.Current(item, now); inside {
		verb := "parar"
		if item.Action == "pause" {
			verb = "pausar"
		}

		data.Text = fmt.Sprintf("Vai %s agora e voltar às %s.", verb, end.Format("15:04"))
	}

	item.Days = 127
	data.Spans = schedule.Spans([]schedule.Schedule{item}, now.Weekday())

	s.render(w, r, http.StatusOK, views.SchedulePreview(data))
}

func (s *server) toggleSchedule(w http.ResponseWriter, r *http.Request) {
	item, ok := s.findSchedule(w, r)
	if !ok {
		return
	}

	if err := s.book.SetEnabled(r.Context(), item, !item.Enabled); err != nil {
		s.fail(w, err)
		return
	}

	schedulesChanged(w)

	if item.Enabled && item.Opened {
		s.render(w, r, http.StatusOK, views.Info(stillStopped))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *server) confirmDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	item, ok := s.findSchedule(w, r)
	if !ok {
		return
	}

	row := views.ScheduleRow{Schedule: item}
	s.render(w, r, http.StatusOK, views.DeleteScheduleDialog(row, time.Now().In(s.Location)))
}

func (s *server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	item, ok := s.findSchedule(w, r)
	if !ok {
		return
	}

	if err := s.book.Delete(r.Context(), item.ID); err != nil {
		s.fail(w, err)
		return
	}

	schedulesChanged(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) findSchedule(w http.ResponseWriter, r *http.Request) (schedule.Schedule, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	item, err := s.Store.Schedule(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, r, http.StatusNotFound, views.Notice("Este horário não existe mais"))
		return schedule.Schedule{}, false
	}

	if err != nil {
		s.fail(w, err)
		return schedule.Schedule{}, false
	}

	return item, true
}

func (s *server) showScheduleForm(w http.ResponseWriter, r *http.Request, status int, form views.ScheduleForm) {
	found, err := s.Containers.List(r.Context())
	if err != nil {
		w.Header().Del("HX-Retarget")
		s.failAction(w, r, err)

		return
	}

	for _, c := range found {
		if !c.Protected {
			form.Containers = append(form.Containers, c.Name)
		}
	}

	// Ao editar, o container pode não existir mais; ele continua na lista para não trocar sozinho.
	if form.Container != "" && !slices.Contains(form.Containers, form.Container) {
		form.Containers = append(form.Containers, form.Container)
	}

	slices.Sort(form.Containers)
	s.render(w, r, status, views.ScheduleDialog(form))
}

func schedulesChanged(w http.ResponseWriter) {
	w.Header().Set("HX-Trigger", "schedules-changed, containers-changed")
}

func parseSchedule(values url.Values) (views.ScheduleForm, schedule.Schedule) {
	form := views.ScheduleForm{
		Container: values.Get("container"),
		Action:    values.Get("action"),
		Start:     values.Get("start"),
		End:       values.Get("end"),
		Errors:    map[string]string{},
	}

	if form.Action != "stop" && form.Action != "pause" {
		form.Errors["action"] = "Escolha parar ou pausar"
	}

	for _, value := range values["day"] {
		if day, err := strconv.Atoi(value); err == nil && day >= 0 && day <= 6 {
			form.Days |= 1 << day
		}
	}

	if form.Days == 0 {
		form.Errors["day"] = "Escolha pelo menos um dia"
	}

	start, startErr := schedule.ParseClock(form.Start)
	if startErr != nil {
		form.Errors["start"] = "Use um horário entre 00:00 e 23:59"
	}

	end, endErr := schedule.ParseClock(form.End)
	if endErr != nil {
		form.Errors["end"] = "Use um horário entre 00:00 e 23:59"
	}

	if startErr == nil && endErr == nil && start == end {
		form.Errors["end"] = "O fim precisa ser diferente do início"
	}

	return form, schedule.Schedule{
		ContainerName: form.Container,
		Action:        form.Action,
		Days:          form.Days,
		StartMinute:   start,
		EndMinute:     end,
	}
}
