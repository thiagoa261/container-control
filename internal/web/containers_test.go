package web

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/docker"
)

type fakeEngine struct {
	mu         sync.Mutex
	containers []docker.Container
	calls      []string
	listErr    error
	actionErr  error
	changes    chan struct{}
	during     func()
	logs       chan docker.LogLine
	logsCtx    context.Context
	recentLogs []docker.LogLine
}

func (f *fakeEngine) List(context.Context) ([]docker.Container, error) {
	return f.containers, f.listErr
}

func (f *fakeEngine) Get(_ context.Context, name string) (docker.Container, error) {
	if f.listErr != nil {
		return docker.Container{}, f.listErr
	}

	for _, c := range f.containers {
		if c.Name == name {
			return c, nil
		}
	}

	return docker.Container{}, docker.ErrNotFound
}

func (f *fakeEngine) call(action, name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, action+" "+name)
	f.mu.Unlock()

	if f.during != nil {
		f.during()
	}

	return f.actionErr
}

func (f *fakeEngine) Start(_ context.Context, n string) error   { return f.call("start", n) }
func (f *fakeEngine) Stop(_ context.Context, n string) error    { return f.call("stop", n) }
func (f *fakeEngine) Pause(_ context.Context, n string) error   { return f.call("pause", n) }
func (f *fakeEngine) Unpause(_ context.Context, n string) error { return f.call("unpause", n) }
func (f *fakeEngine) Restart(_ context.Context, n string) error { return f.call("restart", n) }

func (f *fakeEngine) Recreate(_ context.Context, n string, pull bool) error {
	if pull {
		return f.call("recreate+pull", n)
	}

	return f.call("recreate", n)
}

func (f *fakeEngine) Logs(ctx context.Context, name string, _ int) (<-chan docker.LogLine, error) {
	if _, err := f.Get(ctx, name); err != nil {
		return nil, err
	}

	f.mu.Lock()
	f.logsCtx = ctx
	f.mu.Unlock()

	return f.logs, nil
}

func (f *fakeEngine) RecentLogs(ctx context.Context, name string, tail int) ([]docker.LogLine, error) {
	if _, err := f.Get(ctx, name); err != nil {
		return nil, err
	}

	return f.recentLogs[max(0, len(f.recentLogs)-tail):], nil
}

func (f *fakeEngine) Changes(context.Context) <-chan struct{} { return f.changes }

func newContainersApp(t *testing.T) (*testApp, *fakeEngine, *http.Cookie) {
	t.Helper()

	engine := &fakeEngine{
		changes: make(chan struct{}, 1),
		containers: []docker.Container{
			{Name: "rl-api", Image: "rl-api", Project: "request-logger", State: "running", Since: time.Now()},
			{Name: "painel", Image: "painel", State: "running", Protected: true},
			{Name: "estranho", Image: "<script>alert(1)</script>", State: "exited", ExitCode: 1},
		},
	}

	app := newTestApp(t, func(d *Deps) { d.Containers = containers.New(engine, d.Store) })

	return app, engine, sessionCookie(t, app.login("thiago", testPassword))
}

func (a *testApp) request(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("HX-Request", "true")
	r.AddCookie(cookie)

	return a.send(r)
}

func TestContainersPage(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	body := app.request(http.MethodGet, "/", cookie).Body.String()
	for _, want := range []string{"rl-api", "request-logger", "Este painel", "Saiu com erro", "&lt;script&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q na página", want)
		}
	}

	if strings.Contains(body, "<script>alert") {
		t.Error("o nome da imagem saiu sem escape")
	}
}

func TestContainersPageWithoutDocker(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	engine.listErr = docker.ErrUnavailable

	w := app.request(http.MethodGet, "/", cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Não foi possível falar com o Docker") {
		t.Errorf("status = %d", w.Code)
	}

	if !strings.Contains(w.Body.String(), `aria-label="Principal"`) {
		t.Error("a navegação sumiu")
	}
}

func TestContainerActions(t *testing.T) {
	app, engine, cookie := newContainersApp(t)

	w := app.request(http.MethodPost, "/containers/rl-api/stop", cookie)
	if w.Code != http.StatusNoContent || w.Header().Get("HX-Trigger") != "containers-changed" {
		t.Errorf("status = %d, HX-Trigger = %q", w.Code, w.Header().Get("HX-Trigger"))
	}

	app.request(http.MethodPost, "/containers/rl-api/recreate?pull=1", cookie)
	if got := strings.Join(engine.calls, ", "); got != "stop rl-api, recreate+pull rl-api" {
		t.Errorf("chamadas = %s", got)
	}

	actions, err := app.db.Actions(context.Background(), "rl-api", 0, 1)
	if err != nil || len(actions) != 1 || actions[0].Username != "thiago" {
		t.Errorf("histórico = %+v, erro = %v", actions, err)
	}

	for path, status := range map[string]int{
		"/containers/painel/stop":    http.StatusForbidden,
		"/containers/sumiu/stop":     http.StatusNotFound,
		"/containers/rl-api/destroy": http.StatusNotFound,
	} {
		if w := app.request(http.MethodPost, path, cookie); w.Code != status {
			t.Errorf("%s: status = %d, esperado %d", path, w.Code, status)
		}
	}
}

func TestContainerActionFailures(t *testing.T) {
	app, engine, cookie := newContainersApp(t)

	engine.during = func() {
		engine.during = nil
		if w := app.request(http.MethodPost, "/containers/rl-api/start", cookie); w.Code != http.StatusConflict {
			t.Errorf("ação em andamento: status = %d", w.Code)
		}
	}
	app.request(http.MethodPost, "/containers/rl-api/stop", cookie)

	engine.actionErr = errors.New("porta <3000> em uso")
	w := app.request(http.MethodPost, "/containers/rl-api/start", cookie)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "porta &lt;3000&gt; em uso") {
		t.Errorf("falha do Docker: status = %d, corpo = %s", w.Code, w.Body)
	}
}

func TestConfirmDialogNamesTheContainer(t *testing.T) {
	app, _, cookie := newContainersApp(t)

	for _, action := range []string{"stop", "restart", "recreate"} {
		w := app.request(http.MethodGet, "/containers/rl-api/confirm/"+action, cookie)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "rl-api?") {
			t.Errorf("%s: status = %d", action, w.Code)
		}
	}

	if w := app.request(http.MethodGet, "/containers/rl-api/confirm/start", cookie); w.Code != http.StatusNotFound {
		t.Errorf("start não pede confirmação: status = %d", w.Code)
	}
}

func TestEventsForwardsChanges(t *testing.T) {
	app, engine, cookie := newContainersApp(t)
	server := httptest.NewServer(app)
	defer server.Close()

	r, _ := http.NewRequest(http.MethodGet, server.URL+"/events", nil)
	r.AddCookie(cookie)
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if got := response.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}

	engine.changes <- struct{}{}
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		if lines.Text() == "event: containers" {
			return
		}
	}

	t.Error("o evento não chegou")
}
