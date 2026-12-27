package web

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/store"
)

func TestContainerDetail(t *testing.T) {
	app, _, cookie := newContainersApp(t)
	ctx := context.Background()

	if _, err := app.db.AddSchedule(ctx, store.Schedule{
		ContainerName: "rl-api", Action: "stop", Days: 1 << 5, StartMinute: 1320, EndMinute: 360, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"rl-api", "estranho"} {
		if err := app.db.AddAction(ctx, store.Action{
			ContainerName: name, Action: "start", Origin: "manual", Username: "quem-" + name, OK: true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	page := app.request(http.MethodGet, "/containers/rl-api", cookie).Body.String()
	for _, text := range []string{"request-logger", "No ar", "sex, 22:00 às 06:00", "quem-rl-api", `data-logs="/containers/rl-api/logs"`} {
		if !strings.Contains(page, text) {
			t.Errorf("falta %q no detalhe", text)
		}
	}

	if strings.Contains(page, "quem-estranho") {
		t.Error("o detalhe mostra ações de outro container")
	}

	if list := app.request(http.MethodGet, "/", cookie).Body.String(); !strings.Contains(list, `href="/containers/rl-api"`) {
		t.Error("a lista não leva ao detalhe")
	}
}

func TestDetailOfAProtectedContainerHasNoActions(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	page := app.request(http.MethodGet, "/containers/painel", cookie).Body.String()
	if !strings.Contains(page, "Este painel") || strings.Contains(page, "/containers/painel/confirm") {
		t.Error("o container protegido oferece ações")
	}
}

func TestDetailFailures(t *testing.T) {
	app, engine, cookie := newContainersApp(t)

	r := httptest.NewRequest(http.MethodGet, "/containers/sumiu", nil)
	r.AddCookie(cookie)
	if w := app.send(r); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "não existe mais") {
		t.Errorf("status = %d", w.Code)
	}

	// A atualização automática precisa trocar a tela, e o htmx só troca com 200.
	if w := app.request(http.MethodGet, "/containers/sumiu", cookie); w.Code != http.StatusOK {
		t.Errorf("status da atualização = %d", w.Code)
	}

	engine.listErr = docker.ErrUnavailable
	if w := app.send(r); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "falar com o Docker") {
		t.Errorf("status = %d", w.Code)
	}
}

func TestLogsStream(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	engine.logs = make(chan docker.LogLine, 2)
	engine.logs <- docker.LogLine{At: time.Now(), Text: "<script>alert(1)</script>"}
	engine.logs <- docker.LogLine{At: time.Now(), Text: "falhou", Stderr: true}

	server := httptest.NewServer(app)
	defer server.Close()

	r, _ := http.NewRequest(http.MethodGet, server.URL+"/containers/rl-api/logs", nil)
	r.AddCookie(cookie)
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}

	lines := bufio.NewScanner(response.Body)
	var received string
	for lines.Scan() && !strings.Contains(received, "falhou") {
		received += lines.Text() + "\n"
	}

	if strings.Contains(received, "<script>") || !strings.Contains(received, "&lt;script&gt;") {
		t.Errorf("o log não foi escapado: %s", received)
	}

	if !strings.Contains(received, "log-stderr") {
		t.Errorf("stderr não foi marcado: %s", received)
	}

	response.Body.Close()

	engine.mu.Lock()
	ctx := engine.logsCtx
	engine.mu.Unlock()

	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Error("fechar a página não cancelou a leitura")
	}
}

func TestLogsStreamSaysWhenItEnds(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	engine.logs = make(chan docker.LogLine)
	close(engine.logs)

	w := app.request(http.MethodGet, "/containers/rl-api/logs", cookie)
	if !strings.Contains(w.Body.String(), "event: end") {
		t.Errorf("corpo = %q", w.Body)
	}

	if w := app.request(http.MethodGet, "/containers/sumiu/logs", cookie); w.Code != http.StatusNotFound {
		t.Errorf("status = %d", w.Code)
	}
}
