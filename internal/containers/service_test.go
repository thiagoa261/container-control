package containers

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/thiagoa261/container-control/internal/docker"
	"github.com/thiagoa261/container-control/internal/store"
)

type fakeEngine struct {
	mu         sync.Mutex
	containers map[string]docker.Container
	calls      []string
	err        error
	during     func(ctx context.Context, name string)
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{containers: map[string]docker.Container{
		"rl-api": {ID: "abc123", Name: "rl-api", State: "running"},
		"rl-app": {ID: "def456", Name: "rl-app", State: "running"},
		"painel": {ID: "fff999", Name: "painel", State: "running", Protected: true},
	}}
}

func (f *fakeEngine) call(ctx context.Context, action, name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, action+" "+name)
	f.mu.Unlock()

	if f.during != nil {
		f.during(ctx, name)
	}

	return f.err
}

func (f *fakeEngine) List(context.Context) ([]docker.Container, error) { return nil, nil }

func (f *fakeEngine) Get(_ context.Context, name string) (docker.Container, error) {
	for _, c := range f.containers {
		if c.Name == name || c.ID == name {
			return c, nil
		}
	}

	return docker.Container{}, docker.ErrNotFound
}

func (f *fakeEngine) Start(ctx context.Context, n string) error   { return f.call(ctx, "start", n) }
func (f *fakeEngine) Stop(ctx context.Context, n string) error    { return f.call(ctx, "stop", n) }
func (f *fakeEngine) Pause(ctx context.Context, n string) error   { return f.call(ctx, "pause", n) }
func (f *fakeEngine) Unpause(ctx context.Context, n string) error { return f.call(ctx, "unpause", n) }
func (f *fakeEngine) Restart(ctx context.Context, n string) error { return f.call(ctx, "restart", n) }

func (f *fakeEngine) Recreate(ctx context.Context, n string, pull bool) error {
	if pull {
		return f.call(ctx, "recreate+pull", n)
	}

	return f.call(ctx, "recreate", n)
}

func (f *fakeEngine) Logs(context.Context, string, int) (<-chan docker.LogLine, error) {
	return nil, nil
}

func (f *fakeEngine) RecentLogs(context.Context, string, int) ([]docker.LogLine, error) {
	return nil, nil
}

func (f *fakeEngine) Changes(context.Context) <-chan struct{} { return nil }

type fakeHistory struct {
	mu      sync.Mutex
	actions []store.Action
}

func (h *fakeHistory) AddAction(_ context.Context, a store.Action) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.actions = append(h.actions, a)

	return nil
}

func (h *fakeHistory) ReleaseSchedules(context.Context, string) error { return nil }

var manual = Actor{Origin: OriginManual, Username: "thiago"}

func TestRunCallsTheEngineAndRecordsTheAction(t *testing.T) {
	for _, action := range []string{"start", "stop", "pause", "unpause", "restart"} {
		engine, history := newFakeEngine(), &fakeHistory{}

		if err := New(engine, history).Run(context.Background(), "rl-api", action, manual); err != nil {
			t.Fatalf("%s: %v", action, err)
		}

		if want := []string{action + " rl-api"}; !reflect.DeepEqual(engine.calls, want) {
			t.Errorf("chamadas = %v, esperado %v", engine.calls, want)
		}

		want := []store.Action{{ContainerName: "rl-api", Action: action, Origin: "manual", Username: "thiago", OK: true}}
		if !reflect.DeepEqual(history.actions, want) {
			t.Errorf("histórico = %+v", history.actions)
		}
	}
}

func TestRecreatePassesThePullOption(t *testing.T) {
	engine, history := newFakeEngine(), &fakeHistory{}

	if err := New(engine, history).Recreate(context.Background(), "rl-api", true, manual); err != nil {
		t.Fatal(err)
	}

	if engine.calls[0] != "recreate+pull rl-api" || history.actions[0].Action != "recreate" {
		t.Errorf("chamadas = %v, histórico = %+v", engine.calls, history.actions)
	}
}

func TestRunRecordsFailures(t *testing.T) {
	engine, history := newFakeEngine(), &fakeHistory{}
	engine.err = errors.New("porta 3000 em uso")

	err := New(engine, history).Run(context.Background(), "rl-api", "start", manual)
	if !errors.Is(err, engine.err) {
		t.Fatalf("erro = %v", err)
	}

	if a := history.actions[0]; a.OK || a.Detail != "porta 3000 em uso" {
		t.Errorf("histórico = %+v", a)
	}
}

func TestRunRefusesWhatItCannotTouch(t *testing.T) {
	cases := []struct {
		name, action string
		want         error
	}{
		{"painel", "stop", ErrProtected},
		{"fff999", "stop", ErrProtected},
		{"sumiu", "stop", ErrNotFound},
		{"rl-api", "destroy", ErrInvalidAction},
	}

	for _, c := range cases {
		engine, history := newFakeEngine(), &fakeHistory{}

		err := New(engine, history).Run(context.Background(), c.name, c.action, manual)
		if !errors.Is(err, c.want) {
			t.Errorf("%s %s: erro = %v", c.action, c.name, err)
		}

		if len(engine.calls) != 0 || len(history.actions) != 0 {
			t.Errorf("%s %s: não deveria agir", c.action, c.name)
		}
	}
}

func TestOnlyOneActionPerContainerAtATime(t *testing.T) {
	engine := newFakeEngine()
	service := New(engine, &fakeHistory{})

	engine.during = func(ctx context.Context, name string) {
		if name != "rl-api" {
			return
		}

		if got := service.Pending("rl-api"); got != "stop" {
			t.Errorf("ação em andamento = %q", got)
		}

		// O ID aponta para o mesmo container, então também precisa ser recusado.
		if err := service.Run(ctx, "abc123", "start", manual); !errors.Is(err, ErrBusy) {
			t.Errorf("mesmo container: erro = %v", err)
		}

		if err := service.Run(ctx, "rl-app", "stop", manual); err != nil {
			t.Errorf("outro container: erro = %v", err)
		}
	}

	if err := service.Run(context.Background(), "rl-api", "stop", manual); err != nil {
		t.Fatal(err)
	}

	if got := service.Pending("rl-api"); got != "" {
		t.Errorf("a trava não foi liberada: %q", got)
	}
}

func TestClosingTheBrowserDoesNotInterruptTheAction(t *testing.T) {
	engine, history := newFakeEngine(), &fakeHistory{}
	ctx, cancel := context.WithCancel(context.Background())

	engine.during = func(actionCtx context.Context, _ string) {
		cancel()

		if actionCtx.Err() != nil {
			t.Error("a ação foi cancelada junto com o pedido")
		}

		if _, ok := actionCtx.Deadline(); !ok {
			t.Error("a ação deveria ter um prazo")
		}
	}

	if err := New(engine, history).Run(ctx, "rl-api", "stop", manual); err != nil {
		t.Fatal(err)
	}

	if len(history.actions) != 1 {
		t.Error("a ação não foi registrada")
	}
}

func TestChangesReportsWhenAnActionStartsAndEnds(t *testing.T) {
	engine := newFakeEngine()
	service := New(engine, &fakeHistory{})
	ctx, cancel := context.WithCancel(context.Background())
	changes := service.Changes(ctx)

	engine.during = func(context.Context, string) { <-changes }

	if err := service.Run(ctx, "rl-api", "stop", manual); err != nil {
		t.Fatal(err)
	}

	<-changes
	cancel()

	for range changes {
	}
}
