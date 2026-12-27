package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/store"
)

func (a *testApp) submit(method, path string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Request", "true")
	r.AddCookie(cookie)

	return a.send(r)
}

func scheduleForm(changes ...string) url.Values {
	form := url.Values{
		"container": {"rl-api"}, "action": {"stop"}, "day": {"5"}, "start": {"22:00"}, "end": {"06:00"},
	}

	for i := 0; i < len(changes); i += 2 {
		form[changes[i]] = strings.Fields(changes[i+1])
	}

	return form
}

func TestCreateSchedule(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	w := app.submit(http.MethodPost, "/schedules", cookie, scheduleForm("day", "5 6"))
	if w.Code != http.StatusNoContent || !strings.Contains(w.Header().Get("HX-Trigger"), "schedules-changed") {
		t.Fatalf("status = %d, corpo = %s", w.Code, w.Body)
	}

	list, err := app.db.Schedules(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("agenda = %+v, erro = %v", list, err)
	}

	want := store.Schedule{
		ID: 1, ContainerName: "rl-api", Action: "stop", Days: 0b1100000, StartMinute: 1320, EndMinute: 360, Enabled: true,
	}
	if list[0] != want {
		t.Errorf("horário = %+v", list[0])
	}

	page := app.request(http.MethodGet, "/schedules", cookie).Body.String()
	for _, text := range []string{"rl-api", "sex, sáb", "22:00 às 06:00"} {
		if !strings.Contains(page, text) {
			t.Errorf("falta %q na agenda", text)
		}
	}
}

func TestInvalidScheduleKeepsWhatWasTyped(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	cases := []struct {
		form url.Values
		want string
	}{
		{scheduleForm("day", ""), "Escolha pelo menos um dia"},
		{scheduleForm("end", "22:00"), "O fim precisa ser diferente do início"},
		{scheduleForm("start", "25:00"), "Use um horário entre 00:00 e 23:59"},
		{scheduleForm("container", "sumiu"), "Escolha um container da lista"},
		{scheduleForm("action", "destroy"), "Escolha parar ou pausar"},
	}

	for _, c := range cases {
		w := app.submit(http.MethodPost, "/schedules", cookie, c.form)
		body := w.Body.String()

		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(body, c.want) {
			t.Errorf("%s: status = %d", c.want, w.Code)
		}

		if !strings.Contains(body, `value="`+c.form.Get("end")+`"`) {
			t.Errorf("%s: o valor digitado sumiu", c.want)
		}
	}
}

func TestOverlappingScheduleIsRefused(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	app.submit(http.MethodPost, "/schedules", cookie, scheduleForm())

	w := app.submit(http.MethodPost, "/schedules", cookie, scheduleForm("day", "6", "start", "05:00", "end", "07:00"))
	if w.Code != http.StatusConflict || w.Header().Get("HX-Retarget") != "#dialog" {
		t.Errorf("status = %d, HX-Retarget = %q", w.Code, w.Header().Get("HX-Retarget"))
	}

	if want := "Já existe um horário que cruza com este: sex, 22:00 às 06:00"; !strings.Contains(w.Body.String(), want) {
		t.Errorf("falta %q", want)
	}

	if w := app.submit(http.MethodPut, "/schedules/1", cookie, scheduleForm("end", "07:00")); w.Code != http.StatusNoContent {
		t.Errorf("um horário não cruza com ele mesmo: status = %d", w.Code)
	}
}

func TestProtectedContainerCannotBeScheduled(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	form := app.request(http.MethodGet, "/schedules/new", cookie).Body.String()
	if !strings.Contains(form, `value="rl-api"`) || strings.Contains(form, `value="painel"`) {
		t.Error("as opções deveriam ter rl-api e não ter painel")
	}

	if w := app.submit(http.MethodPost, "/schedules", cookie, scheduleForm("container", "painel")); w.Code != http.StatusForbidden {
		t.Errorf("status = %d", w.Code)
	}
}

func TestScheduleOfAMissingContainer(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	_, err := app.db.AddSchedule(context.Background(), store.Schedule{
		ContainerName: "antigo", Action: "stop", Days: 1, StartMinute: 1, EndMinute: 2, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if page := app.request(http.MethodGet, "/schedules", cookie).Body.String(); !strings.Contains(page, "Container não encontrado") {
		t.Error("o aviso não apareceu")
	}
}

func TestTurnOffAndDeleteSchedule(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	ctx := context.Background()
	app.submit(http.MethodPost, "/schedules", cookie, scheduleForm())

	start := time.Now()
	if err := app.db.SaveScheduleProgress(ctx, store.Schedule{ID: 1, ContainerName: "rl-api", LastWindowStart: &start, Opened: true}); err != nil {
		t.Fatal(err)
	}

	if w := app.request(http.MethodGet, "/schedules/1/delete", cookie); !strings.Contains(w.Body.String(), "Continua parado") {
		t.Error("a exclusão deveria avisar que o container continua parado")
	}

	w := app.request(http.MethodPost, "/schedules/1/toggle", cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Continua parado. Inicie manualmente quando quiser.") {
		t.Errorf("desligar: status = %d", w.Code)
	}

	if s, _ := app.db.Schedule(ctx, 1); s.Enabled {
		t.Errorf("horário = %+v", s)
	}

	if w := app.request(http.MethodPost, "/schedules/1/toggle", cookie); w.Code != http.StatusNoContent {
		t.Errorf("ligar: status = %d", w.Code)
	}

	if w := app.request(http.MethodDelete, "/schedules/1", cookie); w.Code != http.StatusNoContent {
		t.Errorf("excluir: status = %d", w.Code)
	}

	if w := app.request(http.MethodDelete, "/schedules/1", cookie); w.Code != http.StatusNotFound {
		t.Errorf("excluir de novo: status = %d", w.Code)
	}
}

func TestPreviewWarnsWhenTheWindowIsOpen(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	now := time.Now().UTC()

	form := scheduleForm(
		"day", "0 1 2 3 4 5 6",
		"start", now.Add(-time.Hour).Format("15:04"),
		"end", now.Add(time.Hour).Format("15:04"),
	)

	body := app.request(http.MethodGet, "/schedules/preview?"+form.Encode(), cookie).Body.String()
	if !strings.Contains(body, "Vai parar agora e voltar às "+form.Get("end")) {
		t.Errorf("prévia = %s", body)
	}
}

func TestContainersPageShowsTheSchedule(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	now := time.Now().UTC()
	start, end := now.Add(-time.Hour), now.Add(time.Hour)

	id, err := app.db.AddSchedule(context.Background(), store.Schedule{
		ContainerName: "rl-api", Action: "stop", Days: 127, Enabled: true,
		StartMinute: start.Hour()*60 + start.Minute(), EndMinute: end.Hour()*60 + end.Minute(),
	})
	if err != nil {
		t.Fatal(err)
	}

	engine.containers[0].State = "exited"
	if err := app.db.SaveScheduleProgress(context.Background(), store.Schedule{ID: id, ContainerName: "rl-api", LastWindowStart: &start, Opened: true}); err != nil {
		t.Fatal(err)
	}

	page := app.request(http.MethodGet, "/", cookie).Body.String()
	if !strings.Contains(page, "Parado pela agenda") || !strings.Contains(page, "Volta às "+end.Format("15:04")) {
		t.Error("o estado da agenda não apareceu")
	}

	if !strings.Contains(page, "ruler-span") {
		t.Error("a régua não mostra a parada")
	}
}

// Sem isto os botões da lista herdam o filtro dela e o diálogo abre vazio.
func TestScheduleListDoesNotPassItsFilterToButtons(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	page := app.request(http.MethodGet, "/schedules", cookie).Body.String()
	if !strings.Contains(page, `hx-disinherit="hx-select"`) {
		t.Error("a lista repassa hx-select aos botões")
	}
}

func TestTurningAScheduleBackOn(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)

	cases := []struct {
		name       string
		start, end time.Time
		remembers  bool
	}{
		{"na mesma janela ela continua", now.Add(-time.Hour), now.Add(time.Hour), true},
		{"depois do fim ela é esquecida", now.Add(-2 * time.Hour), now.Add(-time.Hour), false},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			app, _, cookie := newContainersApp(t)
			ctx := context.Background()

			id, err := app.db.AddSchedule(ctx, store.Schedule{
				ContainerName: "rl-api", Action: "stop", Days: 127, Enabled: true,
				StartMinute: test.start.Hour()*60 + test.start.Minute(),
				EndMinute:   test.end.Hour()*60 + test.end.Minute(),
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := app.db.SaveScheduleProgress(ctx, store.Schedule{ID: id, ContainerName: "rl-api", LastWindowStart: &test.start, Opened: true}); err != nil {
				t.Fatal(err)
			}

			app.request(http.MethodPost, "/schedules/1/toggle", cookie)
			app.request(http.MethodPost, "/schedules/1/toggle", cookie)

			s, err := app.db.Schedule(ctx, id)
			if err != nil || !s.Enabled || s.Opened != test.remembers || (s.LastWindowStart != nil) != test.remembers {
				t.Errorf("horário = %+v, erro = %v", s, err)
			}
		})
	}
}

func TestRecreateDialogWarnsAboutFilesOutsideVolumes(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	page := app.request(http.MethodGet, "/containers/rl-api/confirm/recreate", cookie).Body.String()
	if !strings.Contains(page, "fora dos volumes") {
		t.Errorf("diálogo = %s", page)
	}
}
